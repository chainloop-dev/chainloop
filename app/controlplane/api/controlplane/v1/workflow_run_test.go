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

package v1_test

import (
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The size limits of a run event, so that a client cannot store large payloads
func TestAttestationServiceRecordEventRequestLimits(t *testing.T) {
	names := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "policy"
		}
		return out
	}

	testCases := []struct {
		desc    string
		mutate  func(ev *v1.WorkflowRunEvent)
		wantErr bool
	}{
		{desc: "a regular event", mutate: func(*v1.WorkflowRunEvent) {}},
		{desc: "a key of 128 characters", mutate: func(ev *v1.WorkflowRunEvent) { ev.Key = strings.Repeat("k", 128) }},
		{desc: "a key over 128 characters", mutate: func(ev *v1.WorkflowRunEvent) { ev.Key = strings.Repeat("k", 129) }, wantErr: true},
		{desc: "a message over 1 KB", mutate: func(ev *v1.WorkflowRunEvent) { ev.Message = strings.Repeat("m", 1025) }, wantErr: true},
		{
			desc: "a material name over 256 characters",
			mutate: func(ev *v1.WorkflowRunEvent) {
				ev.GetMaterial().Name = strings.Repeat("n", 257)
			},
			wantErr: true,
		},
		{
			desc: "100 violated policies",
			mutate: func(ev *v1.WorkflowRunEvent) {
				ev.GetMaterial().Policies = &v1.WorkflowRunEvent_PolicyCounts{ViolatedPolicies: names(100)}
			},
		},
		{
			desc: "over 100 violated policies",
			mutate: func(ev *v1.WorkflowRunEvent) {
				ev.GetMaterial().Policies = &v1.WorkflowRunEvent_PolicyCounts{ViolatedPolicies: names(101)}
			},
			wantErr: true,
		},
	}

	validator, err := protovalidate.New()
	require.NoError(t, err)

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ev := &v1.WorkflowRunEvent{
				Type:       v1.WorkflowRunEvent_TYPE_MATERIAL,
				Key:        "chainloop.material.sbom",
				Status:     v1.WorkflowRunEvent_STATUS_SUCCEEDED,
				Attributes: &v1.WorkflowRunEvent_Material{Material: &v1.WorkflowRunEvent_MaterialAttributes{Name: "sbom"}},
			}
			tc.mutate(ev)

			err := validator.Validate(&v1.AttestationServiceRecordEventRequest{
				WorkflowRunId: "1b4c6f8a-2d3e-4f5a-8b9c-0d1e2f3a4b5c",
				Event:         ev,
			})
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

// The progress values of a custom step (spec issue-3825 R-015)
func TestWorkflowRunEventCustomProgress(t *testing.T) {
	custom := func(current, total int64) *v1.WorkflowRunEvent_Custom {
		return &v1.WorkflowRunEvent_Custom{Custom: &v1.WorkflowRunEvent_CustomAttributes{
			Progress: &v1.WorkflowRunEvent_Progress{Current: current, Total: total},
		}}
	}

	testCases := []struct {
		desc    string
		attrs   *v1.WorkflowRunEvent_Custom
		wantErr bool
	}{
		{desc: "no attributes"},
		{desc: "custom attributes with no progress", attrs: &v1.WorkflowRunEvent_Custom{Custom: &v1.WorkflowRunEvent_CustomAttributes{}}},
		{desc: "progress in the middle", attrs: custom(240, 500)},
		{desc: "progress at zero", attrs: custom(0, 500)},
		{desc: "progress at the total", attrs: custom(500, 500)},
		{desc: "negative current", attrs: custom(-1, 500), wantErr: true},
		{desc: "zero total", attrs: custom(0, 0), wantErr: true},
		{desc: "negative total", attrs: custom(0, -1), wantErr: true},
		{desc: "current over total", attrs: custom(501, 500), wantErr: true},
		// the control plane checks that the attributes match the type, for all types
	}

	validator, err := protovalidate.New()
	require.NoError(t, err)

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			ev := &v1.WorkflowRunEvent{Type: v1.WorkflowRunEvent_TYPE_CUSTOM, Key: "classify-commits", Status: v1.WorkflowRunEvent_STATUS_STARTED}
			if tc.attrs != nil {
				ev.Attributes = tc.attrs
			}

			err := validator.Validate(ev)
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}
