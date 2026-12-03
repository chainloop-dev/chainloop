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

package service

import (
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The step of a material event goes to the control plane and back with the other attributes
func TestWorkflowRunEventMaterialStepRoundTrip(t *testing.T) {
	testCases := []struct {
		name string
		step string
	}{
		{name: "material in a step", step: "sast-report-step"},
		{name: "material with no step"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			in := &pb.WorkflowRunEvent{
				Type:   pb.WorkflowRunEvent_TYPE_MATERIAL,
				Key:    "chainloop.material.sast-report",
				Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
				Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
					Name: "sast-report", Step: tc.step,
				}},
			}

			ev, err := pbWorkflowRunEventToBiz(in)
			require.NoError(t, err)
			require.NotNil(t, ev.Attributes.Material)
			assert.Equal(t, tc.step, ev.Attributes.Material.Step)

			out := bizWorkflowRunEventToPb(ev)
			assert.Equal(t, tc.step, out.GetMaterial().GetStep())
		})
	}
}

// The progress of an event goes to the control plane and back (spec issue-3825 R-015)
func TestWorkflowRunEventProgressRoundTrip(t *testing.T) {
	testCases := []struct {
		name     string
		progress *pb.WorkflowRunEvent_Progress
	}{
		{name: "progress", progress: &pb.WorkflowRunEvent_Progress{Current: 240, Total: 500}},
		{name: "progress at zero", progress: &pb.WorkflowRunEvent_Progress{Current: 0, Total: 500}},
		{name: "no progress"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := pbWorkflowRunEventToBiz(&pb.WorkflowRunEvent{
				Type:     pb.WorkflowRunEvent_TYPE_CUSTOM,
				Key:      "classify-commits",
				Status:   pb.WorkflowRunEvent_STATUS_STARTED,
				Progress: tc.progress,
			})
			require.NoError(t, err)

			out := bizWorkflowRunEventToPb(ev)
			assert.Nil(t, out.GetAttributes())
			if tc.progress == nil {
				assert.Nil(t, out.GetProgress())
				return
			}
			require.NotNil(t, out.GetProgress())
			assert.Equal(t, tc.progress.GetCurrent(), out.GetProgress().GetCurrent())
			assert.Equal(t, tc.progress.GetTotal(), out.GetProgress().GetTotal())
		})
	}
}
