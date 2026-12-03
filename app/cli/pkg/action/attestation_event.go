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

package action

import (
	"context"
	"fmt"
	"strings"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/rs/zerolog"
)

// RunEventTypeCustom is the type of a step that the pipeline records
const RunEventTypeCustom = "custom"

// Statuses of a run event
const (
	RunEventStatusStarted   = "started"
	RunEventStatusSucceeded = "succeeded"
	RunEventStatusFailed    = "failed"
	RunEventStatusCanceled  = "canceled"
	RunEventStatusSkipped   = "skipped"
)

// RunEventStatuses are the statuses that a custom run event accepts
var RunEventStatuses = []string{RunEventStatusStarted, RunEventStatusSucceeded, RunEventStatusFailed, RunEventStatusCanceled, RunEventStatusSkipped}

// runEventStatusToPb limits the statuses that the CLI accepts to the ones of the spec (R-013)
var runEventStatusToPb = map[string]pb.WorkflowRunEvent_Status{
	RunEventStatusStarted:   pb.WorkflowRunEvent_STATUS_STARTED,
	RunEventStatusSucceeded: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
	RunEventStatusFailed:    pb.WorkflowRunEvent_STATUS_FAILED,
	RunEventStatusCanceled:  pb.WorkflowRunEvent_STATUS_CANCELED,
	RunEventStatusSkipped:   pb.WorkflowRunEvent_STATUS_SKIPPED,
}

// ParseRunEventStatus returns the API status of a custom run event
func ParseRunEventStatus(s string) (pb.WorkflowRunEvent_Status, error) {
	st, ok := runEventStatusToPb[s]
	if !ok {
		return pb.WorkflowRunEvent_STATUS_UNSPECIFIED, fmt.Errorf("invalid status %q, valid options are %s", s, strings.Join(RunEventStatuses, ", "))
	}

	return st, nil
}

type AttestationEventOpts struct {
	*ActionsOpts
	LocalStatePath string
}

// AttestationEvent records a custom step of the pipeline on the run of the attestation in progress
type AttestationEvent struct {
	*ActionsOpts
	localStatePath string
}

func NewAttestationEvent(cfg *AttestationEventOpts) *AttestationEvent {
	return &AttestationEvent{ActionsOpts: cfg.ActionsOpts, localStatePath: cfg.LocalStatePath}
}

// Run records the event, with the progress of the step when it is not nil. It returns false,
// with no error, when the attestation is a dry run, which has no run in the control plane.
// The event is informational only: the caller must not fail the pipeline on its error.
func (action *AttestationEvent) Run(ctx context.Context, attestationID, key string, st pb.WorkflowRunEvent_Status, message string, progress *pb.WorkflowRunEvent_Progress) (bool, error) {
	event := &pb.WorkflowRunEvent{
		Type:    pb.WorkflowRunEvent_TYPE_CUSTOM,
		Key:     key,
		Status:  st,
		Message: message,
	}
	if progress != nil {
		// check the values before anything else, with the rules of the control plane
		if err := validateRunEventProgress(progress); err != nil {
			return false, err
		}
		event.Attributes = &pb.WorkflowRunEvent_Custom{Custom: &pb.WorkflowRunEvent_CustomAttributes{Progress: progress}}
	}

	// the caller reports the error, so the recorder does not log it again
	var recorder *runEventRecorder
	if attestationID != "" {
		// with remote state, the attestation ID is the run ID. The control plane rejects
		// a run that is not in progress, so the state is not downloaded.
		recorder = newRunEventRecorder(action.CPConnection, attestationID, zerolog.Nop())
	} else {
		state, err := action.localState(ctx)
		if err != nil {
			return false, err
		}
		if state.GetDryRun() {
			return false, nil
		}
		recorder = newRunEventRecorderFromState(action.CPConnection, state, zerolog.Nop())
	}

	if err := recorder.Record(ctx, event); err != nil {
		return false, err
	}

	return true, nil
}

// localState loads the crafting state of the attestation in progress from the local state file
func (action *AttestationEvent) localState(ctx context.Context) (*api.CraftingState, error) {
	c, err := newCrafter(&newCrafterStateOpts{localStatePath: action.localStatePath}, action.CPConnection, crafter.WithLogger(&action.Logger))
	if err != nil {
		return nil, fmt.Errorf("failed to load crafter: %w", err)
	}

	if initialized, err := c.AlreadyInitialized(ctx, ""); err != nil {
		return nil, fmt.Errorf("checking if attestation is already initialized: %w", err)
	} else if !initialized {
		return nil, ErrAttestationNotInitialized
	}

	if err := c.LoadCraftingState(ctx, ""); err != nil {
		return nil, fmt.Errorf("loading existing attestation: %w", err)
	}

	return c.CraftingState.CraftingState, nil
}
