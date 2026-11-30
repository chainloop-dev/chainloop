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
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
)

var workflowRunEventTracer = otelx.Tracer("chainloop-controlplane", "biz/workflowrunevent")

const (
	// MaxWorkflowRunEvents is the maximum number of events that a run can hold
	MaxWorkflowRunEvents = 1000
	// MaxWorkflowRunEventMessageBytes is the maximum size of an event message
	MaxWorkflowRunEventMessageBytes = 1024
	// WorkflowRunEventKeyAttestation is the key of the events that open and close the timeline of a run
	WorkflowRunEventKeyAttestation = "chainloop.attestation"
	// workflowRunEventKeyPrefix is the prefix of the keys of the automatic events
	workflowRunEventKeyPrefix = "chainloop."
	// workflowRunEventExpiredMessage is the message of the closing event of an expired run
	workflowRunEventExpiredMessage = "expired"
	// maxWorkflowRunEventStringBytes and maxWorkflowRunEventPolicyNames are the API bounds of
	// an attribute string and of a list of policy names
	maxWorkflowRunEventStringBytes = 256
	maxWorkflowRunEventPolicyNames = 100
)

type WorkflowRunEventSource string

const (
	WorkflowRunEventSourceCLI          WorkflowRunEventSource = "cli"
	WorkflowRunEventSourceControlPlane WorkflowRunEventSource = "control_plane"
)

// Values implements the ent enum interface
func (WorkflowRunEventSource) Values() []string {
	return []string{string(WorkflowRunEventSourceCLI), string(WorkflowRunEventSourceControlPlane)}
}

type WorkflowRunEventType string

const (
	WorkflowRunEventTypeAttestation WorkflowRunEventType = "attestation"
	WorkflowRunEventTypeMaterial    WorkflowRunEventType = "material"
)

// Values implements the ent enum interface
func (WorkflowRunEventType) Values() []string {
	return []string{string(WorkflowRunEventTypeAttestation), string(WorkflowRunEventTypeMaterial)}
}

type WorkflowRunEventStatus string

const (
	WorkflowRunEventStatusStarted   WorkflowRunEventStatus = "started"
	WorkflowRunEventStatusSucceeded WorkflowRunEventStatus = "succeeded"
	WorkflowRunEventStatusFailed    WorkflowRunEventStatus = "failed"
	WorkflowRunEventStatusCanceled  WorkflowRunEventStatus = "canceled"
)

// Values implements the ent enum interface
func (WorkflowRunEventStatus) Values() []string {
	return []string{
		string(WorkflowRunEventStatusStarted), string(WorkflowRunEventStatusSucceeded),
		string(WorkflowRunEventStatusFailed), string(WorkflowRunEventStatusCanceled),
	}
}

// WorkflowRunEvent is a progress event of a workflow run.
// It is unsigned, informational data and never part of the attestation.
type WorkflowRunEvent struct {
	ID            uuid.UUID
	WorkflowRunID uuid.UUID
	// Set by the control plane when it receives the event
	CreatedAt *time.Time
	Source    WorkflowRunEventSource
	Type      WorkflowRunEventType
	// Events with the same key are one step of the timeline
	Key        string
	Status     WorkflowRunEventStatus
	Message    string
	Attributes *WorkflowRunEventAttributes
}

// WorkflowRunEventAttributes holds the typed attributes of an event. Only the field
// that matches the type of the event is set.
type WorkflowRunEventAttributes struct {
	Attestation *WorkflowRunEventAttestationAttributes `json:"attestation,omitempty"`
	Material    *WorkflowRunEventMaterialAttributes    `json:"material,omitempty"`
}

type WorkflowRunEventAttestationAttributes struct {
	ContractName      string `json:"contract_name,omitempty"`
	ContractRevision  int32  `json:"contract_revision,omitempty"`
	RunnerType        string `json:"runner_type,omitempty"`
	RemoteState       bool   `json:"remote_state,omitempty"`
	CLIVersion        string `json:"cli_version,omitempty"`
	AttestationDigest string `json:"attestation_digest,omitempty"`
	// Results of the attestation policies: the ones evaluated at init on the start event,
	// the ones of the stored attestation on the closing event
	Policies *WorkflowRunEventPolicyCounts `json:"policies,omitempty"`
	// Gated policies with violations in the stored attestation, empty when the check was
	// bypassed. Set on the closing event only.
	BlockingPolicies []string `json:"blocking_policies,omitempty"`
}

type WorkflowRunEventMaterialAttributes struct {
	Name             string                        `json:"name,omitempty"`
	MaterialType     string                        `json:"material_type,omitempty"`
	Value            string                        `json:"value,omitempty"`
	Digest           string                        `json:"digest,omitempty"`
	InContract       bool                          `json:"in_contract,omitempty"`
	AddedByCollector bool                          `json:"added_by_collector,omitempty"`
	Policies         *WorkflowRunEventPolicyCounts `json:"policies,omitempty"`
}

type WorkflowRunEventPolicyCounts struct {
	Evaluated        int32    `json:"evaluated,omitempty"`
	Passed           int32    `json:"passed,omitempty"`
	Violated         int32    `json:"violated,omitempty"`
	Skipped          int32    `json:"skipped,omitempty"`
	ViolatedPolicies []string `json:"violated_policies,omitempty"`
}

type WorkflowRunEventRepo interface {
	// Create stores the event. It locks the run and rejects the event when the run is not
	// in progress or it already holds maxEvents events.
	Create(ctx context.Context, event *WorkflowRunEvent, maxEvents int) (*WorkflowRunEvent, error)
	// List returns the events of a run, oldest first. When afterID is set, it returns only
	// the events recorded after that one. An afterID of another run returns no events.
	List(ctx context.Context, runID uuid.UUID, afterID *uuid.UUID) ([]*WorkflowRunEvent, error)
	// DeleteOlderThan deletes up to limit events created before t, and returns how many it deleted.
	DeleteOlderThan(ctx context.Context, t time.Time, limit int) (int, error)
}

type WorkflowRunEventUseCase struct {
	repo   WorkflowRunEventRepo
	logger *log.Helper
}

func NewWorkflowRunEventUseCase(repo WorkflowRunEventRepo, logger log.Logger) *WorkflowRunEventUseCase {
	return &WorkflowRunEventUseCase{repo: repo, logger: log.NewHelper(log.With(logger, "component", "biz.WorkflowRunEvent"))}
}

// Record stores an event that the CLI sent. The run must be in progress.
func (uc *WorkflowRunEventUseCase) Record(ctx context.Context, runID string, event *WorkflowRunEvent) (*WorkflowRunEvent, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventTracer, "WorkflowRunEventUseCase.Record")
	defer span.End()

	runUUID, err := uuid.Parse(runID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	if event == nil {
		return nil, NewErrValidationStr("event is required")
	}

	if err := validateWorkflowRunEvent(event); err != nil {
		return nil, err
	}

	ev := *event
	ev.WorkflowRunID = runUUID
	ev.Source = WorkflowRunEventSourceCLI

	return uc.repo.Create(ctx, &ev, MaxWorkflowRunEvents)
}

func validateWorkflowRunEvent(ev *WorkflowRunEvent) error {
	if !strings.HasPrefix(ev.Key, workflowRunEventKeyPrefix) {
		return NewErrValidationStr(fmt.Sprintf("event key must start with %q", workflowRunEventKeyPrefix))
	}

	if len(ev.Message) > MaxWorkflowRunEventMessageBytes {
		return NewErrValidationStr(fmt.Sprintf("event message is longer than %d bytes", MaxWorkflowRunEventMessageBytes))
	}

	// the type of each attribute field that is set
	var set []WorkflowRunEventType
	if attrs := ev.Attributes; attrs != nil {
		if attrs.Attestation != nil {
			set = append(set, WorkflowRunEventTypeAttestation)
		}
		if attrs.Material != nil {
			set = append(set, WorkflowRunEventTypeMaterial)
		}
	}

	if !slices.Contains(ev.Type.Values(), string(ev.Type)) {
		return NewErrValidationStr(fmt.Sprintf("unsupported event type %q", ev.Type))
	}

	if len(set) > 1 || (len(set) == 1 && set[0] != ev.Type) {
		return NewErrValidationStr(fmt.Sprintf("event attributes do not match the event type %q", ev.Type))
	}

	return nil
}

// List returns the events of a run, oldest first.
func (uc *WorkflowRunEventUseCase) List(ctx context.Context, runID string, afterID string) ([]*WorkflowRunEvent, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventTracer, "WorkflowRunEventUseCase.List")
	defer span.End()

	runUUID, err := uuid.Parse(runID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	var afterUUID *uuid.UUID
	if afterID != "" {
		id, err := uuid.Parse(afterID)
		if err != nil {
			return nil, NewErrInvalidUUID(err)
		}
		afterUUID = &id
	}

	return uc.repo.List(ctx, runUUID, afterUUID)
}

// DeleteOlderThan deletes the events created before t, in batches of batchSize.
// It returns the number of deleted events.
func (uc *WorkflowRunEventUseCase) DeleteOlderThan(ctx context.Context, t time.Time, batchSize int) (int, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventTracer, "WorkflowRunEventUseCase.DeleteOlderThan")
	defer span.End()

	var total int
	for {
		n, err := uc.repo.DeleteOlderThan(ctx, t, batchSize)
		if err != nil {
			return total, fmt.Errorf("deleting workflow run events: %w", err)
		}
		total += n

		if n < batchSize {
			return total, nil
		}
	}
}

// WorkflowRunPolicyResults are the policy results of a stored attestation. The closing
// event of its run carries them.
type WorkflowRunPolicyResults struct {
	// Results of the attestation policies
	Policies *WorkflowRunEventPolicyCounts
	// Gated policies with violations, empty when the check was bypassed
	BlockingPolicies []string
}

// PolicyResultsFromPredicate returns the policy results of a stored attestation. It returns
// nil when the predicate does not hold its evaluations, for example when they are in the CAS.
func PolicyResultsFromPredicate(p chainloop.NormalizablePredicate) *WorkflowRunPolicyResults {
	if p == nil || len(p.GetPolicyEvaluations()) == 0 {
		return nil
	}

	res := &WorkflowRunPolicyResults{Policies: &WorkflowRunEventPolicyCounts{}}
	for key, evs := range p.GetPolicyEvaluations() {
		for _, ev := range evs {
			violated := slices.ContainsFunc(ev.Violations, func(v *chainloop.PolicyViolation) bool { return !v.Suppress })
			if violated && ev.Gate {
				res.BlockingPolicies = append(res.BlockingPolicies, truncateBytes(ev.Name, maxWorkflowRunEventStringBytes))
			}

			// The materials have their own events
			if key != chainloop.AttPolicyEvaluation {
				continue
			}

			counts := res.Policies
			counts.Evaluated++
			switch {
			case ev.Skipped:
				counts.Skipped++
			case violated:
				counts.Violated++
				if len(counts.ViolatedPolicies) < maxWorkflowRunEventPolicyNames {
					counts.ViolatedPolicies = append(counts.ViolatedPolicies, truncateBytes(ev.Name, maxWorkflowRunEventStringBytes))
				}
			default:
				counts.Passed++
			}
		}
	}

	if status := p.GetPolicyEvaluationStatus(); status != nil && status.Bypassed {
		res.BlockingPolicies = nil
	}

	// A policy attached to several materials is one blocking policy
	slices.Sort(res.BlockingPolicies)
	res.BlockingPolicies = slices.Compact(res.BlockingPolicies)
	if len(res.BlockingPolicies) > maxWorkflowRunEventPolicyNames {
		res.BlockingPolicies = res.BlockingPolicies[:maxWorkflowRunEventPolicyNames]
	}

	if res.Policies.Evaluated == 0 {
		res.Policies = nil
	}

	return res
}

// ClosingWorkflowRunEvent returns the event that closes the timeline of a run when it
// gets the given status. It returns nil for a status that does not finish the run.
// The policy results are set only on the event of a stored attestation.
func ClosingWorkflowRunEvent(runID uuid.UUID, runStatus WorkflowRunStatus, reason, attestationDigest string, policies *WorkflowRunPolicyResults) *WorkflowRunEvent {
	ev := &WorkflowRunEvent{
		WorkflowRunID: runID,
		Source:        WorkflowRunEventSourceControlPlane,
		Type:          WorkflowRunEventTypeAttestation,
		Key:           WorkflowRunEventKeyAttestation,
	}

	switch runStatus {
	case WorkflowRunSuccess:
		// Automatic events that succeed have no message
		ev.Status = WorkflowRunEventStatusSucceeded
		attrs := &WorkflowRunEventAttestationAttributes{AttestationDigest: attestationDigest}
		if policies != nil {
			attrs.Policies = policies.Policies
			attrs.BlockingPolicies = policies.BlockingPolicies
		}
		if attrs.AttestationDigest != "" || attrs.Policies != nil || len(attrs.BlockingPolicies) > 0 {
			ev.Attributes = &WorkflowRunEventAttributes{Attestation: attrs}
		}
	case WorkflowRunCancelled:
		ev.Status = WorkflowRunEventStatusCanceled
		ev.Message = truncateBytes(reason, MaxWorkflowRunEventMessageBytes)
	case WorkflowRunError:
		ev.Status = WorkflowRunEventStatusFailed
		ev.Message = truncateBytes(reason, MaxWorkflowRunEventMessageBytes)
	case WorkflowRunExpired:
		ev.Status = WorkflowRunEventStatusFailed
		ev.Message = workflowRunEventExpiredMessage
	default:
		return nil
	}

	return ev
}

// truncateBytes cuts s to at most n bytes without splitting a UTF-8 character
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}

	cut := s[:n]
	// drop a trailing partial rune
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}

	return cut
}
