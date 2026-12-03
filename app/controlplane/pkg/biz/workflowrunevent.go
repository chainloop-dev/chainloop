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
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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
	// MaxWorkflowRunEventCustomKeyChars is the maximum length of the key of a custom event
	MaxWorkflowRunEventCustomKeyChars = 64
	// workflowRunEventKeyPrefix is the prefix of the keys of the automatic events
	workflowRunEventKeyPrefix = "chainloop."
	// workflowRunEventExpiredMessage is the message of the closing event of an expired run
	workflowRunEventExpiredMessage = "expired"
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
	// WorkflowRunEventTypeCustom is a step that the pipeline records. Its only attributes are
	// WorkflowRunEventCustomAttributes.
	WorkflowRunEventTypeCustom WorkflowRunEventType = "custom"
)

// Values implements the ent enum interface
func (WorkflowRunEventType) Values() []string {
	return []string{string(WorkflowRunEventTypeAttestation), string(WorkflowRunEventTypeMaterial), string(WorkflowRunEventTypeCustom)}
}

// workflowRunEventCustomKeyRe is the format of annotation names, as in the annotation name
// rule of workflowcontract/v1/crafting_schema.proto. It has no dot, so a custom key never
// matches the key of an automatic event.
var workflowRunEventCustomKeyRe = regexp.MustCompile(`^[\w-]+$`)

type WorkflowRunEventStatus string

const (
	WorkflowRunEventStatusStarted   WorkflowRunEventStatus = "started"
	WorkflowRunEventStatusSucceeded WorkflowRunEventStatus = "succeeded"
	WorkflowRunEventStatusFailed    WorkflowRunEventStatus = "failed"
	WorkflowRunEventStatusCanceled  WorkflowRunEventStatus = "canceled"
	// WorkflowRunEventStatusSkipped is a step that did not run. Only custom events accept it.
	WorkflowRunEventStatusSkipped WorkflowRunEventStatus = "skipped"
)

// Values implements the ent enum interface
func (WorkflowRunEventStatus) Values() []string {
	return []string{
		string(WorkflowRunEventStatusStarted), string(WorkflowRunEventStatusSucceeded),
		string(WorkflowRunEventStatusFailed), string(WorkflowRunEventStatusCanceled),
		string(WorkflowRunEventStatusSkipped),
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
	Custom      *WorkflowRunEventCustomAttributes      `json:"custom,omitempty"`
}

// WorkflowRunEventCustomAttributes holds the attributes of a custom step
type WorkflowRunEventCustomAttributes struct {
	// Progress of the step. A step reports its progress with repeated started events.
	Progress *WorkflowRunEventProgress `json:"progress,omitempty"`
}

// WorkflowRunEventProgress is the progress of a step, for example 240 of 500 commits.
// Current is at least 0 and at most Total, and Total is more than 0.
type WorkflowRunEventProgress struct {
	Current int64 `json:"current"`
	Total   int64 `json:"total"`
}

type WorkflowRunEventAttestationAttributes struct {
	ContractName      string `json:"contract_name,omitempty"`
	ContractRevision  int32  `json:"contract_revision,omitempty"`
	RunnerType        string `json:"runner_type,omitempty"`
	RemoteState       bool   `json:"remote_state,omitempty"`
	CLIVersion        string `json:"cli_version,omitempty"`
	AttestationDigest string `json:"attestation_digest,omitempty"`
	// Results of the attestation policies evaluated at init
	Policies *WorkflowRunEventPolicyCounts `json:"policies,omitempty"`
	// Materials that the attestation expects, from the contract and its policy groups, as
	// init resolves them. Set on the start event.
	ExpectedMaterials []*WorkflowRunEventExpectedMaterial `json:"expected_materials,omitempty"`
}

type WorkflowRunEventExpectedMaterial struct {
	Name         string `json:"name"`
	MaterialType string `json:"material_type,omitempty"`
	Optional     bool   `json:"optional,omitempty"`
	// Set when the material is one of a group, of which one is required
	Group string `json:"group,omitempty"`
}

type WorkflowRunEventMaterialAttributes struct {
	Name             string                        `json:"name,omitempty"`
	MaterialType     string                        `json:"material_type,omitempty"`
	Value            string                        `json:"value,omitempty"`
	Digest           string                        `json:"digest,omitempty"`
	InContract       bool                          `json:"in_contract,omitempty"`
	AddedByCollector bool                          `json:"added_by_collector,omitempty"`
	Policies         *WorkflowRunEventPolicyCounts `json:"policies,omitempty"`
	// Key of the custom step that added the material. It has the format of a custom key.
	Step string `json:"step,omitempty"`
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
	// List returns the events of a run, oldest first
	List(ctx context.Context, runID uuid.UUID) ([]*WorkflowRunEvent, error)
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
	// the key format depends on the type, so the type comes first
	if !slices.Contains(ev.Type.Values(), string(ev.Type)) {
		return NewErrValidationStr(fmt.Sprintf("unsupported event type %q", ev.Type))
	}

	if err := validateWorkflowRunEventKey(ev); err != nil {
		return err
	}

	// the automatic events describe actions of the CLI, which always run
	if ev.Status == WorkflowRunEventStatusSkipped && ev.Type != WorkflowRunEventTypeCustom {
		return NewErrValidationStr(fmt.Sprintf("only custom events can be %q", WorkflowRunEventStatusSkipped))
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
		if attrs.Custom != nil {
			set = append(set, WorkflowRunEventTypeCustom)
		}
	}

	if len(set) > 1 || (len(set) == 1 && set[0] != ev.Type) {
		return NewErrValidationStr(fmt.Sprintf("event attributes do not match the event type %q", ev.Type))
	}

	// the step of a material names a custom step, so it has the format of a custom key
	if m := ev.Attributes; m != nil && m.Material != nil && m.Material.Step != "" {
		if err := validateWorkflowRunEventCustomKey("material step", m.Material.Step); err != nil {
			return err
		}
	}

	if c := ev.Attributes; c != nil && c.Custom != nil && c.Custom.Progress != nil {
		if p := c.Custom.Progress; p.Current < 0 || p.Total <= 0 || p.Current > p.Total {
			return NewErrValidationStr(fmt.Sprintf("invalid progress %d/%d: current must be from 0 to total, and total more than 0", p.Current, p.Total))
		}
	}

	return nil
}

// validateWorkflowRunEventKey checks the key format of the event type. Automatic events
// use the "chainloop." prefix. Custom events use the format of annotation names.
func validateWorkflowRunEventKey(ev *WorkflowRunEvent) error {
	if ev.Type == WorkflowRunEventTypeCustom {
		return validateWorkflowRunEventCustomKey("custom event key", ev.Key)
	}

	if !strings.HasPrefix(ev.Key, workflowRunEventKeyPrefix) {
		return NewErrValidationStr(fmt.Sprintf("event key must start with %q", workflowRunEventKeyPrefix))
	}

	return nil
}

// validateWorkflowRunEventCustomKey checks the format of a custom key. The label names the
// field in the error.
func validateWorkflowRunEventCustomKey(label, key string) error {
	// the format is ASCII only, so the byte length is the character count
	if len(key) > MaxWorkflowRunEventCustomKeyChars {
		return NewErrValidationStr(fmt.Sprintf("%s is longer than %d characters", label, MaxWorkflowRunEventCustomKeyChars))
	}

	if !workflowRunEventCustomKeyRe.MatchString(key) {
		return NewErrValidationStr(fmt.Sprintf("%s %q must contain only letters, digits, _ and -", label, key))
	}

	return nil
}

// List returns the events of a run, oldest first.
func (uc *WorkflowRunEventUseCase) List(ctx context.Context, runID string) ([]*WorkflowRunEvent, error) {
	ctx, span := otelx.Start(ctx, workflowRunEventTracer, "WorkflowRunEventUseCase.List")
	defer span.End()

	runUUID, err := uuid.Parse(runID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.repo.List(ctx, runUUID)
}

// ClosingWorkflowRunEvent returns the event that closes the timeline of a run when it
// gets the given status. It returns nil for a status that does not finish the run.
func ClosingWorkflowRunEvent(runID uuid.UUID, runStatus WorkflowRunStatus, reason, attestationDigest string) *WorkflowRunEvent {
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
		if attestationDigest != "" {
			ev.Attributes = &WorkflowRunEventAttributes{
				Attestation: &WorkflowRunEventAttestationAttributes{AttestationDigest: attestationDigest},
			}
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
