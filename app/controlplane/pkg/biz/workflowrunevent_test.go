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

	"buf.build/go/protovalidate"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sbomKey      = "chainloop.material.sbom"
	shortText    = "abc"
	errCustomKey = "custom event key"
	classifyKey  = "classify-commits"
	errProgress  = "invalid progress"
)

func TestValidateWorkflowRunEvent(t *testing.T) {
	material := &WorkflowRunEventAttributes{Material: &WorkflowRunEventMaterialAttributes{Name: "sbom"}}
	materialInStep := func(step string) *WorkflowRunEventAttributes {
		return &WorkflowRunEventAttributes{Material: &WorkflowRunEventMaterialAttributes{Name: "sbom", Step: step}}
	}
	attestation := &WorkflowRunEventAttributes{Attestation: &WorkflowRunEventAttestationAttributes{ContractName: "build"}}
	progress := func(current, total int64) *WorkflowRunEventAttributes {
		return &WorkflowRunEventAttributes{Custom: &WorkflowRunEventCustomAttributes{
			Progress: &WorkflowRunEventProgress{Current: current, Total: total},
		}}
	}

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
			event:   &WorkflowRunEvent{Type: "other", Key: "chainloop.x"},
			wantErr: "unsupported event type",
		},
		{
			name:  "custom event",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "sast-scan"},
		},
		{
			name:  "custom key with letters, digits, _ and -",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "Unit_tests-2"},
		},
		{
			name:  "custom key at the limit",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars)},
		},
		{
			name:    "custom key with a dot",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "chainloop.attestation"},
			wantErr: errCustomKey,
		},
		{
			name:    "custom key with a space",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "sast scan"},
			wantErr: errCustomKey,
		},
		{
			name:    "empty custom key",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom},
			wantErr: errCustomKey,
		},
		{
			name:    "custom key over the limit",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars+1)},
			wantErr: "longer than",
		},
		{
			name:  "skipped custom event",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "dast-scan", Status: WorkflowRunEventStatusSkipped},
		},
		{
			name:    "skipped material event",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Status: WorkflowRunEventStatusSkipped, Attributes: material},
			wantErr: "only custom events",
		},
		{
			name:    "skipped attestation event",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeAttestation, Key: WorkflowRunEventKeyAttestation, Status: WorkflowRunEventStatusSkipped},
			wantErr: "only custom events",
		},
		{
			name:    "custom event with attributes",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: "sast-scan", Attributes: material},
			wantErr: "do not match",
		},
		{
			name:  "material event in a step",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: materialInStep("sast-scan")},
		},
		{
			name:  "material step at the limit",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: materialInStep(strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars))},
		},
		{
			name:    "material step with a dot",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: materialInStep("chainloop.attestation")},
			wantErr: "material step",
		},
		{
			name:    "material step over the limit",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: materialInStep(strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars+1))},
			wantErr: "material step is longer than",
		},
		{
			name:    "message over the limit",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Message: strings.Repeat("a", MaxWorkflowRunEventMessageBytes+1)},
			wantErr: "longer than",
		},
		{
			name:  "custom event with progress",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(240, 500)},
		},
		{
			name:  "custom event with progress at zero",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(0, 500)},
		},
		{
			name:  "custom event with progress at the total",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(500, 500)},
		},
		{
			name:  "custom attributes with no progress",
			event: &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: &WorkflowRunEventAttributes{Custom: &WorkflowRunEventCustomAttributes{}}},
		},
		{
			name:    "progress with a negative current",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(-1, 500)},
			wantErr: errProgress,
		},
		{
			name:    "progress with a zero total",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(0, 0)},
			wantErr: errProgress,
		},
		{
			name:    "progress with current over total",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeCustom, Key: classifyKey, Attributes: progress(501, 500)},
			wantErr: errProgress,
		},
		{
			name:    "progress on a material event",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Attributes: progress(1, 2)},
			wantErr: "do not match",
		},
		{
			name:    "progress on an attestation event",
			event:   &WorkflowRunEvent{Type: WorkflowRunEventTypeAttestation, Key: WorkflowRunEventKeyAttestation, Attributes: progress(1, 2)},
			wantErr: "do not match",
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
		wantNil     bool
		wantStatus  WorkflowRunEventStatus
		wantMessage string
		wantDigest  string
	}{
		{name: "store", status: WorkflowRunSuccess, reason: "ignored", digest: "sha256:abc", wantStatus: WorkflowRunEventStatusSucceeded, wantDigest: "sha256:abc"},
		{name: "cancellation", status: WorkflowRunCancelled, reason: "stopped", wantStatus: WorkflowRunEventStatusCanceled, wantMessage: "stopped"},
		{name: "failure", status: WorkflowRunError, reason: "build failed", wantStatus: WorkflowRunEventStatusFailed, wantMessage: "build failed"},
		{name: "expiry", status: WorkflowRunExpired, wantStatus: WorkflowRunEventStatusFailed, wantMessage: "expired"},
		{name: "not a final status", status: WorkflowRunInitialized, wantNil: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := ClosingWorkflowRunEvent(runID, tc.status, tc.reason, tc.digest)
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
			if tc.wantDigest != "" {
				assert.Equal(t, tc.wantDigest, got.Attributes.Attestation.AttestationDigest)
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

// The step of a material event names a custom step, so it MUST validate exactly as the key
// of a custom event that the record API takes (spec issue-3878 R-001). The CLI checks the step
// with the proto rule before it sends it, so the proto rule must agree too.
func TestMaterialStepValidatesAsCustomEventKey(t *testing.T) {
	testCases := []struct {
		name    string
		key     string
		wantErr bool
	}{
		{name: "letters, digits, _ and -", key: "sast_scan-2"},
		{name: "at the limit", key: strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars)},
		{name: "over the limit", key: strings.Repeat("a", MaxWorkflowRunEventCustomKeyChars+1), wantErr: true},
		{name: "a dot", key: "chainloop.attestation", wantErr: true},
		{name: "a space", key: "sast scan", wantErr: true},
		{name: "a slash", key: "sast/scan", wantErr: true},
		{name: "a non-ASCII letter", key: "análisis", wantErr: true},
		{name: "a new line", key: "sast\n", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			customErr := validateWorkflowRunEvent(&WorkflowRunEvent{
				Type: WorkflowRunEventTypeCustom, Key: tc.key, Status: WorkflowRunEventStatusStarted,
			})
			stepErr := validateWorkflowRunEvent(&WorkflowRunEvent{
				Type: WorkflowRunEventTypeMaterial, Key: sbomKey, Status: WorkflowRunEventStatusSucceeded,
				Attributes: &WorkflowRunEventAttributes{Material: &WorkflowRunEventMaterialAttributes{Name: "sbom", Step: tc.key}},
			})
			protoErr := protovalidate.Validate(&pb.WorkflowRunEvent_MaterialAttributes{Step: tc.key})

			assert.Equal(t, tc.wantErr, customErr != nil, "custom event key: %v", customErr)
			assert.Equal(t, tc.wantErr, stepErr != nil, "material step: %v", stepErr)
			assert.Equal(t, tc.wantErr, protoErr != nil, "proto rule of the material step: %v", protoErr)
		})
	}
}
