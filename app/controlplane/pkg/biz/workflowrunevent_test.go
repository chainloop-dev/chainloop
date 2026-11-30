//
// Copyright 2026 The Chainloop Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package biz

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPolicyResultsFromPredicate(t *testing.T) {
	violation := []*chainloop.PolicyViolation{{Message: "bad"}}
	suppressed := []*chainloop.PolicyViolation{{Message: "accepted", Suppress: true}}
	evaluations := map[string][]*chainloop.PolicyEvaluation{
		chainloop.AttPolicyEvaluation: {
			{Name: "att-passed"},
			{Name: "att-skipped", Skipped: true},
			{Name: "att-violated", Violations: violation},
			{Name: "att-suppressed", Violations: suppressed},
			{Name: "att-gate", Gate: true, Violations: violation},
		},
		"sbom":  {{Name: "sbom-gate", Gate: true, Violations: violation}, {Name: "sbom-advisory", Violations: violation}},
		"image": {{Name: "sbom-gate", Gate: true, Violations: violation}, {Name: "suppressed-gate", Gate: true, Violations: suppressed}},
	}

	testCases := []struct {
		name      string
		predicate chainloop.NormalizablePredicate
		want      *WorkflowRunPolicyResults
	}{
		{
			name:      "attestation policy counts and the gates of all the policies",
			predicate: &chainloop.ProvenancePredicateV02{PolicyEvaluations: evaluations},
			want: &WorkflowRunPolicyResults{
				Policies:         &WorkflowRunEventPolicyCounts{Evaluated: 5, Passed: 2, Violated: 2, Skipped: 1, ViolatedPolicies: []string{"att-violated", "att-gate"}},
				BlockingPolicies: []string{"att-gate", "sbom-gate"},
			},
		},
		{
			name:      "bypassed check has no blocking policies",
			predicate: &chainloop.ProvenancePredicateV02{PolicyEvaluations: evaluations, PolicyBlockBypassEnabled: true},
			want: &WorkflowRunPolicyResults{
				Policies: &WorkflowRunEventPolicyCounts{Evaluated: 5, Passed: 2, Violated: 2, Skipped: 1, ViolatedPolicies: []string{"att-violated", "att-gate"}},
			},
		},
		{
			name: "material policies only",
			predicate: &chainloop.ProvenancePredicateV02{PolicyEvaluations: map[string][]*chainloop.PolicyEvaluation{
				"sbom": {{Name: "sbom-advisory"}},
			}},
			want: &WorkflowRunPolicyResults{},
		},
		{
			name:      "evaluations not in the predicate",
			predicate: &chainloop.ProvenancePredicateV02{},
		},
		{
			name: "no predicate",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, PolicyResultsFromPredicate(tc.predicate))
		})
	}
}

const (
	sbomKey   = "chainloop.material.sbom"
	shortText = "abc"
)

func TestValidateWorkflowRunEvent(t *testing.T) {
	material := &WorkflowRunEventAttributes{Material: &WorkflowRunEventMaterialAttributes{Name: "sbom"}}
	attestation := &WorkflowRunEventAttributes{Attestation: &WorkflowRunEventAttestationAttributes{BlockingPolicies: []string{"gate"}}}

	testCases := []struct {
		name    string
		event   *WorkflowRunEvent
		wantErr string
	}{
		{
			name:  "material event",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: material},
		},
		{
			name:  "event with no attributes",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeAttestation, Key: WorkflowRunEventKeyAttestation},
		},
		{
			name:    "key that is not automatic",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: "sbom", Attributes: material},
			wantErr: "must start with",
		},
		{
			name:    "attributes of another type",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: attestation},
			wantErr: "do not match",
		},
		{
			name:    "unknown type",
			event:   &WorkflowRunEvent{Type: "custom", Key: "chainloop.x"},
			wantErr: "unsupported event type",
		},
		{
			name:    "message over the limit",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Message: strings.Repeat("a", MaxWorkflowRunEventMessageBytes+1)},
			wantErr: "longer than",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateWorkflowRunEvent(tc.event)
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.True(t, IsErrValidation(err))
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestClosingWorkflowRunEvent(t *testing.T) {
	runID := uuid.New()

	testCases := []struct {
		name        string
		status      WorkflowRunStatus
		reason      string
		digest      string
		policies    *WorkflowRunPolicyResults
		wantNil     bool
		wantStatus  WorkflowRunEventStatus
		wantMessage string
		wantAttrs   *WorkflowRunEventAttestationAttributes
	}{
		{name: "store", status: WorkflowRunSuccess, reason: "ignored", digest: "sha256:abc", wantStatus: WorkflowRunEventStatusSucceeded,
			wantAttrs: &WorkflowRunEventAttestationAttributes{AttestationDigest: "sha256:abc"}},
		{name: "store with policy results", status: WorkflowRunSuccess, digest: "sha256:abc",
			policies:   &WorkflowRunPolicyResults{Policies: &WorkflowRunEventPolicyCounts{Evaluated: 1, Violated: 1}, BlockingPolicies: []string{"gate"}},
			wantStatus: WorkflowRunEventStatusSucceeded,
			wantAttrs: &WorkflowRunEventAttestationAttributes{AttestationDigest: "sha256:abc",
				Policies: &WorkflowRunEventPolicyCounts{Evaluated: 1, Violated: 1}, BlockingPolicies: []string{"gate"}}},
		{name: "policy results only on a stored attestation", status: WorkflowRunError, reason: "build failed",
			policies:   &WorkflowRunPolicyResults{BlockingPolicies: []string{"gate"}},
			wantStatus: WorkflowRunEventStatusFailed, wantMessage: "build failed"},
		{name: "cancellation", status: WorkflowRunCancelled, reason: "stopped", wantStatus: WorkflowRunEventStatusCanceled, wantMessage: "stopped"},
		{name: "failure", status: WorkflowRunError, reason: "build failed", wantStatus: WorkflowRunEventStatusFailed, wantMessage: "build failed"},
		{name: "expiry", status: WorkflowRunExpired, wantStatus: WorkflowRunEventStatusFailed, wantMessage: "expired"},
		{name: "not a final status", status: WorkflowRunInitialized, wantNil: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClosingWorkflowRunEvent(runID, tc.status, tc.reason, tc.digest, tc.policies)
			if tc.wantNil {
				assert.Nil(t, got)
				return
			}

			require.NotNil(t, got)
			assert.Equal(t, runID, got.WorkflowRunID)
			assert.Equal(t, WorkflowRunEventSourceControlPlane, got.Source)
			assert.Equal(t, WorkflowRunEventKeyAttestation, got.Key)
			assert.Equal(t, tc.wantStatus, got.Status)
			assert.Equal(t, tc.wantMessage, got.Message)
			if tc.wantAttrs != nil {
				assert.Equal(t, tc.wantAttrs, got.Attributes.Attestation)
			} else {
				assert.Nil(t, got.Attributes)
			}
		})
	}
}

func TestTruncateBytes(t *testing.T) {
	testCases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{name: "short", in: shortText, n: 5, want: shortText},
		{name: "cut", in: "abcdef", n: 3, want: "abc"},
		// "é" is two bytes, so a cut in the middle drops it
		{name: "no partial rune", in: "aé", n: 2, want: "a"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := truncateBytes(tc.in, tc.n)
			assert.Equal(t, tc.want, got)
			assert.True(t, utf8.ValidString(got))
		})
	}
}
