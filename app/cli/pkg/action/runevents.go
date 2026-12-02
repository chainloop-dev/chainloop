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
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials"

	"buf.build/go/protovalidate"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// runEventTimeout bounds each call, so that progress never slows down the attestation much
	runEventTimeout = 2 * time.Second
	// runEventMaxMessageBytes is the limit of the control plane for an event message,
	// see the max_bytes rule of WorkflowRunEvent.message in workflow_run.proto
	runEventMaxMessageBytes = 1024
	// runEventMaxValueChars is the limit of the control plane for a material value,
	// see the max_len rule of WorkflowRunEvent.MaterialAttributes.value in workflow_run.proto
	runEventMaxValueChars = 256
	// runEventMaxPolicyNames is the limit of the control plane for a list of policy names,
	// see the max_items rules of PolicyCounts in workflow_run.proto
	runEventMaxPolicyNames = 100
	// runEventMaxExpectedMaterials is the limit of the control plane for the list of expected
	// materials, see the max_items rule of AttestationAttributes.expected_materials
	runEventMaxExpectedMaterials = 1000
	// runEventMaxArchiveMaterials is the number of materials of an archive add above which
	// the add records one summary event instead of one event for each material
	runEventMaxArchiveMaterials = 20

	runEventKeyPrefix         = "chainloop."
	runEventKeyAttestation    = runEventKeyPrefix + "attestation"
	runEventKeyMaterial       = runEventKeyPrefix + "material"
	runEventKeyMaterialPrefix = runEventKeyMaterial + "."
)

// ValidateRunEventStep checks a step with the rules of the control plane for the step
// of a material event: the format and the limit of a custom key. The rule is the one of
// the API, so the CLI does not keep its own copy.
func ValidateRunEventStep(step string) error {
	if err := protovalidate.Validate(&pb.WorkflowRunEvent_MaterialAttributes{Step: step}); err != nil {
		return fmt.Errorf("invalid step %q, it must contain only letters, digits, _ and -, up to 64 characters", step)
	}

	return nil
}

// ValidateRunEventProgress checks the progress of a custom event with the rules of the control plane
func ValidateRunEventProgress(p *pb.WorkflowRunEvent_Progress) error {
	if err := protovalidate.Validate(p); err != nil {
		return fmt.Errorf("invalid progress: %w", err)
	}

	return nil
}

// runEventRecorder sends progress events of an attestation to the control plane.
// Events are informational only: callers must never stop the attestation on its error.
// It turns itself off for the rest of the command when the control plane does not know the call.
type runEventRecorder struct {
	client   pb.AttestationServiceClient
	runID    string
	logger   zerolog.Logger
	timeout  time.Duration
	disabled bool
	// step is the custom step that the material events belong to, from attestation add --step
	step string
}

// withStep puts each material event that the recorder sends in the custom step. The step is
// progress data only, so a step that the control plane does not allow is dropped with a
// warning: the control plane would reject the whole event.
func (r *runEventRecorder) withStep(step string) *runEventRecorder {
	if step == "" {
		return r
	}
	if err := ValidateRunEventStep(step); err != nil {
		r.logger.Warn().Err(err).Str("step", step).Msg("the material is added with no step")
		return r
	}

	r.step = step
	return r
}

// newRunEventRecorder returns a recorder for the run. An empty run ID, for example
// in a dry run, returns a recorder that sends nothing.
func newRunEventRecorder(conn *grpc.ClientConn, runID string, logger zerolog.Logger) *runEventRecorder {
	r := &runEventRecorder{runID: runID, logger: logger, timeout: runEventTimeout, disabled: runID == "" || conn == nil}
	if conn != nil {
		r.client = pb.NewAttestationServiceClient(conn)
	}

	return r
}

// newRunEventRecorderFromState returns a recorder for the run of the crafting state
func newRunEventRecorderFromState(conn *grpc.ClientConn, state *api.CraftingState, logger zerolog.Logger) *runEventRecorder {
	var runID string
	if !state.GetDryRun() {
		runID = state.GetAttestation().GetWorkflow().GetWorkflowRunId()
	}

	return newRunEventRecorder(conn, runID, logger)
}

// Record sends the event. It returns the error of the call, so that a caller that must
// tell the user can do it, but it already logged it.
func (r *runEventRecorder) Record(ctx context.Context, event *pb.WorkflowRunEvent) error {
	if r == nil || r.disabled || event == nil {
		return nil
	}

	event.Message = truncateBytes(event.GetMessage(), runEventMaxMessageBytes)
	if m := event.GetMaterial(); m != nil {
		m.Value = truncateChars(m.GetValue(), runEventMaxValueChars)
		capPolicyNames(m.GetPolicies())
		if r.step != "" {
			m.Step = r.step
		}
	}
	if a := event.GetAttestation(); a != nil {
		capPolicyNames(a.GetPolicies())
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	_, err := r.client.RecordEvent(ctx, &pb.AttestationServiceRecordEventRequest{WorkflowRunId: r.runID, Event: event})
	if err == nil {
		return nil
	}

	switch status.Code(err) {
	case codes.Unimplemented:
		// an older control plane, stop sending for the rest of the command
		r.disabled = true
		r.logger.Debug().Err(err).Msg("the control plane does not support run events")
	case codes.InvalidArgument, codes.FailedPrecondition:
		r.logger.Warn().Err(err).Str("key", event.GetKey()).Msg("the control plane rejected a progress event")
	default:
		r.logger.Debug().Err(err).Str("key", event.GetKey()).Msg("failed to record a progress event")
	}

	return err
}

// attestationStartedEvent opens the timeline of the run. It is sent at the end of init,
// so it holds the results of the attestation policies evaluated at init.
func attestationStartedEvent(state *api.CraftingState, remoteState bool, cliVersion string) *pb.WorkflowRunEvent {
	att := state.GetAttestation()
	var revision int32
	if r, err := strconv.ParseInt(att.GetWorkflow().GetSchemaRevision(), 10, 32); err == nil {
		revision = int32(r)
	}

	return &pb.WorkflowRunEvent{
		Type:   pb.WorkflowRunEvent_TYPE_ATTESTATION,
		Key:    runEventKeyAttestation,
		Status: pb.WorkflowRunEvent_STATUS_STARTED,
		Attributes: &pb.WorkflowRunEvent_Attestation{Attestation: &pb.WorkflowRunEvent_AttestationAttributes{
			ContractName:      att.GetWorkflow().GetContractName(),
			ContractRevision:  revision,
			RunnerType:        att.GetRunnerType().String(),
			RemoteState:       remoteState,
			CliVersion:        cliVersion,
			Policies:          policyCounts(state, ""),
			ExpectedMaterials: expectedMaterials(state),
		}},
	}
}

// expectedMaterials returns the materials that the attestation expects, as init resolved
// them: the contract and its policy groups, with interpolated names. The control plane
// builds the progress of the run from them.
func expectedMaterials(state *api.CraftingState) []*pb.WorkflowRunEvent_ExpectedMaterial {
	materials := state.GetMaterials()
	if len(materials) > runEventMaxExpectedMaterials {
		materials = materials[:runEventMaxExpectedMaterials]
	}

	out := make([]*pb.WorkflowRunEvent_ExpectedMaterial, 0, len(materials))
	for _, m := range materials {
		out = append(out, &pb.WorkflowRunEvent_ExpectedMaterial{
			Name: m.GetName(), MaterialType: m.GetType().String(), Optional: m.GetOptional(), Group: m.GetGroup(),
		})
	}

	return out
}

// materialAddedEvent describes a material in the crafting state. It holds only the
// name, the type, the value that attestation status shows, the digest, and policy counts.
func materialAddedEvent(c *crafter.Crafter, m *AttestationStatusMaterial, addedByCollector bool) *pb.WorkflowRunEvent {
	name := m.Name
	return &pb.WorkflowRunEvent{
		Type:   pb.WorkflowRunEvent_TYPE_MATERIAL,
		Key:    runEventKeyMaterialPrefix + name,
		Status: pb.WorkflowRunEvent_STATUS_SUCCEEDED,
		Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
			Name:             name,
			MaterialType:     m.Type,
			Value:            m.Value,
			Digest:           m.Hash,
			InContract:       c.IsMaterialInContract(name),
			AddedByCollector: addedByCollector,
			Policies:         policyCounts(c.CraftingState.CraftingState, name),
		}},
	}
}

// materialFailedEvent records a failed add, with the error text
func materialFailedEvent(c *crafter.Crafter, name, materialType, value string, addErr error) *pb.WorkflowRunEvent {
	key := runEventKeyMaterialPrefix + name
	if name == "" {
		// the name is generated on add, so a failed add with no name has none
		key = runEventKeyMaterial
	}

	return &pb.WorkflowRunEvent{
		Type:    pb.WorkflowRunEvent_TYPE_MATERIAL,
		Key:     key,
		Status:  pb.WorkflowRunEvent_STATUS_FAILED,
		Message: addErr.Error(),
		Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
			Name:         name,
			MaterialType: materialType,
			Value:        displayValue(value),
			InContract:   name != "" && c.IsMaterialInContract(name),
		}},
	}
}

// archiveAddedEvent summarizes an add that expanded an archive into many materials.
// It has the archive file name as value, the sum of the policy counts of the materials,
// and a message with the number of materials.
func archiveAddedEvent(c *crafter.Crafter, name, materialType, archivePath string, results []*AttestationStatusMaterial) *pb.WorkflowRunEvent {
	value := displayValue(archivePath)
	if name == "" {
		// with no --name, the archive file name names the step
		name = filepath.Base(archivePath)
		for _, ext := range []string{".tar.gz", ".tgz", ".tar", ".zip"} {
			if trimmed, ok := strings.CutSuffix(name, ext); ok {
				name = trimmed
				break
			}
		}
	}

	counts := &pb.WorkflowRunEvent_PolicyCounts{}
	for _, r := range results {
		pc := policyCounts(c.CraftingState.CraftingState, r.Name)
		counts.Evaluated += pc.GetEvaluated()
		counts.Passed += pc.GetPassed()
		counts.Violated += pc.GetViolated()
		counts.Skipped += pc.GetSkipped()
		counts.ViolatedPolicies = append(counts.ViolatedPolicies, pc.GetViolatedPolicies()...)
	}
	slices.Sort(counts.ViolatedPolicies)
	counts.ViolatedPolicies = slices.Compact(counts.ViolatedPolicies)

	return &pb.WorkflowRunEvent{
		Type:    pb.WorkflowRunEvent_TYPE_MATERIAL,
		Key:     runEventKeyMaterialPrefix + name,
		Status:  pb.WorkflowRunEvent_STATUS_SUCCEEDED,
		Message: fmt.Sprintf("%d materials from the archive", len(results)),
		Attributes: &pb.WorkflowRunEvent_Material{Material: &pb.WorkflowRunEvent_MaterialAttributes{
			Name:         name,
			MaterialType: materialType,
			Value:        value,
			InContract:   c.IsMaterialInContract(name),
			Policies:     counts,
		}},
	}
}

// archiveEvidenceMaterial returns the EVIDENCE material that an archive add stores for the
// archive itself, or nil. The expanded materials and the archive reference each other.
func archiveEvidenceMaterial(c *crafter.Crafter, results []*AttestationStatusMaterial) *AttestationStatusMaterial {
	if len(results) == 0 {
		return nil
	}

	state := c.CraftingState.GetAttestation().GetMaterials()
	first := results[0].Name
	refs := strings.Split(state[first].GetAnnotations()[materials.AnnotationMaterialReferences], ",")
	for _, ref := range refs {
		m, ok := state[ref]
		if !ok || m.GetMaterialType() != schemaapi.CraftingSchema_Material_EVIDENCE {
			continue
		}

		back := strings.Split(m.GetAnnotations()[materials.AnnotationMaterialReferences], ",")
		if !slices.Contains(back, first) {
			continue
		}

		res, err := attMaterialToAction(m)
		if err != nil {
			return nil
		}
		return res
	}

	return nil
}

// collectedMaterialEvents describe the materials in the state, which collectors added at init
func collectedMaterialEvents(c *crafter.Crafter, logger zerolog.Logger) []*pb.WorkflowRunEvent {
	materials := c.CraftingState.GetAttestation().GetMaterials()
	events := make([]*pb.WorkflowRunEvent, 0, len(materials))
	for _, m := range materials {
		res, err := attMaterialToAction(m)
		if err != nil {
			logger.Debug().Err(err).Str("material", m.GetId()).Msg("skipping the progress event of a collected material")
			continue
		}
		events = append(events, materialAddedEvent(c, res, true))
	}

	return events
}

// policyCounts counts the policy evaluations of a material, or of the attestation when
// materialName is empty. A violation that an assessment suppresses does not count.
func policyCounts(state *api.CraftingState, materialName string) *pb.WorkflowRunEvent_PolicyCounts {
	counts := &pb.WorkflowRunEvent_PolicyCounts{}
	for _, ev := range state.GetAttestation().GetPolicyEvaluations() {
		if ev.GetMaterialName() != materialName {
			continue
		}

		counts.Evaluated++
		switch {
		case ev.GetSkipped():
			counts.Skipped++
		case hasUnsuppressedViolation(ev):
			counts.Violated++
			counts.ViolatedPolicies = append(counts.ViolatedPolicies, ev.GetName())
		default:
			counts.Passed++
		}
	}

	return counts
}

func hasUnsuppressedViolation(ev *api.PolicyEvaluation) bool {
	for _, v := range ev.GetViolations() {
		if !v.GetSuppress() {
			return true
		}
	}

	return false
}

// displayValue returns the file name of a path, or the value itself, as attestation status shows it
func displayValue(value string) string {
	if fi, err := os.Stat(value); err == nil && !fi.IsDir() {
		return filepath.Base(value)
	}

	return value
}

// capPolicyNames keeps the first violated policy names that the control plane accepts.
// The counts stay complete.
func capPolicyNames(c *pb.WorkflowRunEvent_PolicyCounts) {
	if c != nil && len(c.ViolatedPolicies) > runEventMaxPolicyNames {
		c.ViolatedPolicies = c.ViolatedPolicies[:runEventMaxPolicyNames]
	}
}

// truncateBytes cuts s to at most n bytes without splitting a UTF-8 character
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}

	cut := s[:n]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}

	return cut
}

// truncateChars cuts s to at most n characters
func truncateChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}

	return string([]rune(s)[:n])
}
