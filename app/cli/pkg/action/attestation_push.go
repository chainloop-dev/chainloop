//
// Copyright 2024-2026 The Chainloop Authors.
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
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"time"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	v1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer"
	crChainloop "github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/chainloop-dev/chainloop/pkg/attestation/signer"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/policies"
	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type AttestationPushOpts struct {
	*ActionsOpts
	KeyPath, CLIVersion, CLIDigest, BundlePath string
	CASURI                                     string
	CASCAPath                                  string
	ConnectionInsecure                         bool
	LocalStatePath                             string
	SignServerOpts                             *SignServerOpts
	// NoPolicyGates tells that the caller does not enforce policy gates after the push,
	// so the push event never reports a blocked push
	NoPolicyGates bool
}

// SignServerOpts holds SignServer integration options
type SignServerOpts struct {
	// CA certificate for TLS connection
	CAPath string
	// (optional) Client cert and passphrase for mutual TLS authentication
	AuthClientCertPath, AuthClientCertPass string
}

type AttestationResult struct {
	Digest   string                   `json:"digest"`
	Envelope *dsse.Envelope           `json:"envelope"`
	Status   *AttestationStatusResult `json:"status"`
	// UIDashboardURL is the base URL of the web dashboard, as reported by the
	// control plane at attestation init, or empty when the deployment has no
	// UI configured.
	UIDashboardURL string `json:"ui_dashboard_url,omitempty"`
}

// GetOrganization returns the organization the attestation was pushed to as
// reported by the control plane, or an empty string when unknown. Nil-safe.
func (r *AttestationResult) GetOrganization() string {
	if r == nil || r.Status == nil || r.Status.WorkflowMeta == nil {
		return ""
	}

	return r.Status.WorkflowMeta.Organization
}

type AttestationPush struct {
	*ActionsOpts
	keyPath, cliVersion, cliDigest, bundlePath string
	casURI                                     string
	casCAPath                                  string
	connectionInsecure                         bool
	localStatePath                             string
	signServerOpts                             *SignServerOpts
	noPolicyGates                              bool
	*newCrafterOpts
}

func NewAttestationPush(cfg *AttestationPushOpts) (*AttestationPush, error) {
	opts := []crafter.NewOpt{crafter.WithLogger(&cfg.Logger), crafter.WithAuthRawToken(cfg.AuthTokenRaw)}
	return &AttestationPush{
		ActionsOpts:        cfg.ActionsOpts,
		keyPath:            cfg.KeyPath,
		cliVersion:         cfg.CLIVersion,
		cliDigest:          cfg.CLIDigest,
		bundlePath:         cfg.BundlePath,
		casURI:             cfg.CASURI,
		casCAPath:          cfg.CASCAPath,
		connectionInsecure: cfg.ConnectionInsecure,
		signServerOpts:     cfg.SignServerOpts,
		noPolicyGates:      cfg.NoPolicyGates,
		localStatePath:     cfg.LocalStatePath,
		newCrafterOpts:     &newCrafterOpts{cpConnection: cfg.CPConnection, opts: opts},
	}, nil
}

func (action *AttestationPush) Run(ctx context.Context, attestationID string, runtimeAnnotations map[string]string, bypassPolicyCheck bool) (*AttestationResult, error) {
	useRemoteState := attestationID != ""
	// initialize the crafter. If attestation-id is provided we assume the attestation is performed using remote state
	crafter, err := newCrafter(&newCrafterStateOpts{enableRemoteState: useRemoteState, localStatePath: action.localStatePath}, action.CPConnection, action.opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load crafter: %w", err)
	}

	if initialized, err := crafter.AlreadyInitialized(ctx, attestationID); err != nil {
		return nil, fmt.Errorf("checking if attestation is already initialized: %w", err)
	} else if !initialized {
		return nil, ErrAttestationNotInitialized
	}

	// Retrieve attestation status
	statusAction, err := NewAttestationStatus(&AttestationStatusOpts{
		ActionsOpts: action.ActionsOpts, UseAttestationRemoteState: useRemoteState, isPushed: true, LocalStatePath: action.localStatePath,
	})

	if err != nil {
		return nil, fmt.Errorf("creating status action: %w", err)
	}

	attestationStatus, err := statusAction.Run(ctx, attestationID)
	if err != nil {
		return nil, fmt.Errorf("creating running status action: %w", err)
	}

	if err := crafter.LoadCraftingState(ctx, attestationID); err != nil {
		action.Logger.Err(err).Msg("loading existing attestation")
		return nil, err
	}

	// Annotations
	craftedAnnotations := make(map[string]string, 0)
	// 1 - Set annotations that come from the contract
	for _, v := range crafter.CraftingState.GetAnnotations() {
		craftedAnnotations[v.Name] = v.Value
	}

	// 1b - Preserve annotations already set on the attestation (e.g. the
	// chainloop.dev/is-pull-request marker from PR mode). These are treated
	// as non-overridable, same as contract annotations.
	for k, v := range crafter.CraftingState.GetAttestation().GetAnnotations() {
		craftedAnnotations[k] = v
	}

	// 2 - Populate annotation values from the ones provided at runtime
	// a) we do not allow overriding values that come from the contract
	// b) we allow runtime annotations not specified in the contract
	for kr, vr := range runtimeAnnotations {
		if v, found := craftedAnnotations[kr]; found && v != "" {
			// NOTE: we do not allow overriding values that come from the contract
			action.Logger.Info().Str("annotation", kr).Msg("contract annotation can't be changed, skipping")
		} else {
			// Set it only if it's not set
			craftedAnnotations[kr] = vr
		}
	}

	// Make sure all the annotation values are now set
	// This is in fact validated below but by manually checking we can provide a better error message
	for k, v := range craftedAnnotations {
		var missingAnnotations []string
		if v == "" {
			missingAnnotations = append(missingAnnotations, k)
		}

		if len(missingAnnotations) > 0 {
			return nil, fmt.Errorf("annotations %q required", missingAnnotations)
		}
	}
	// Set the annotations
	crafter.CraftingState.Attestation.Annotations = craftedAnnotations

	if err := crafter.ValidateAttestation(); err != nil {
		return nil, err
	}

	action.Logger.Debug().Msg("validation completed")

	// Update status annotations
	finalAnnotations := make([]*Annotation, 0, len(craftedAnnotations))
	for name, value := range craftedAnnotations {
		finalAnnotations = append(finalAnnotations, &Annotation{
			Name:  name,
			Value: value,
		})
	}

	if attestationStatus != nil {
		attestationStatus.Annotations = finalAnnotations
	}

	// Indicate that we are done with the attestation
	crafter.CraftingState.Attestation.FinishedAt = timestamppb.New(time.Now())
	crafter.CraftingState.Attestation.BypassPolicyCheck = bypassPolicyCheck

	signerOpts := &signer.Opts{Vaultclient: pb.NewSigningServiceClient(action.CPConnection)}
	if action.signServerOpts != nil {
		signerOpts.SignServerOpts = &signer.SignServerOpts{
			CAPath:             action.signServerOpts.CAPath,
			AuthClientCertPath: action.signServerOpts.AuthClientCertPath,
			AuthClientCertPass: action.signServerOpts.AuthClientCertPass,
		}
	}
	sig, err := signer.GetSigner(action.keyPath, action.Logger, signerOpts)
	if err != nil {
		return nil, fmt.Errorf("creating signer: %w", err)
	}

	attClient := pb.NewAttestationServiceClient(action.CPConnection)
	renderer, err := renderer.NewAttestationRenderer(crafter.CraftingState, attClient, action.cliVersion, action.cliDigest, sig,
		renderer.WithLogger(action.Logger), renderer.WithBundleOutputPath(action.bundlePath))
	if err != nil {
		return nil, err
	}

	// execute policy evaluations
	// We do not want to evaluate policies here during render since we want to do it in a separate step
	statement, err := renderer.RenderStatement(ctx)
	if err != nil {
		return nil, fmt.Errorf("rendering statement: %w", err)
	}

	// Add attestation-level policy evaluations
	if err := crafter.EvaluateAttestationPolicies(ctx, attestationID, statement, policies.EvalPhasePush); err != nil {
		return nil, fmt.Errorf("evaluating attestation policies: %w", err)
	}

	// Update the status result with the definitive push-phase evaluation against the final statement
	attestationStatus.PolicyEvaluations, attestationStatus.HasPolicyViolations = getPolicyEvaluations(crafter)

	// Upload policy evaluations bundle to CAS when an external backend is available
	if evaluations := crafter.CraftingState.GetAttestation().GetPolicyEvaluations(); !crafter.CraftingState.DryRun && len(evaluations) > 0 {
		casBackend := &casclient.CASBackend{Name: "not-set"}
		workflowRunID := crafter.CraftingState.GetAttestation().GetWorkflow().GetWorkflowRunId()
		_, connectionCloserFn, getCASErr := getCASBackend(ctx, attClient, workflowRunID, action.casCAPath, action.casURI, action.connectionInsecure, action.Logger, casBackend, action.CLIVersion)
		if connectionCloserFn != nil {
			// nolint: errcheck
			defer connectionCloserFn()
		}

		if getCASErr != nil || casBackend.Uploader == nil {
			action.Logger.Debug().Msg("CAS backend is inline, skipping policy evaluations bundle upload")
		} else {
			ref, uploadErr := uploadPolicyEvaluationsBundle(ctx, evaluations, casBackend.Uploader)
			if uploadErr != nil {
				return nil, fmt.Errorf("uploading policy evaluations bundle to CAS: %w", uploadErr)
			}
			if ref != nil {
				renderer.SetPolicyEvaluationsRef(ref)
			}
		}
	}

	// render final attestation with all the evaluated policies inside
	envelope, bundle, err := renderer.Render(ctx)
	if err != nil {
		return nil, err
	}

	attestationResult := &AttestationResult{Envelope: envelope, Status: attestationStatus}

	action.Logger.Debug().Msg("render completed")
	if crafter.CraftingState.DryRun {
		action.Logger.Info().Msg("dry-run completed, push skipped")
		// We are done, remove the existing att state
		if err := crafter.Reset(ctx, attestationID); err != nil {
			return nil, err
		}

		return attestationResult, nil
	}

	workflow := crafter.CraftingState.Attestation.GetWorkflow()

	// Progress events are best effort, they never stop the push. The push command
	// enforces the same gates after the attestation is stored.
	recordPushEvent(ctx, newRunEventRecorderFromState(action.CPConnection, crafter.CraftingState.CraftingState, action.Logger),
		crafter.CraftingState.CraftingState, attestationStatus.PolicyEvaluations, bypassPolicyCheck || action.noPolicyGates)

	attestationResult.Digest, err = pushToControlPlane(ctx, action.CPConnection, bundle, workflow.GetWorkflowRunId(), workflow.GetVersion().GetMarkAsReleased())
	if err != nil {
		return nil, fmt.Errorf("pushing to control plane: %w", err)
	}

	// Build attestation view URL
	attestationResult.UIDashboardURL = crafter.CraftingState.UiDashboardUrl
	attestationResult.Status.AttestationViewURL = buildAttestationViewURL(attestationResult.UIDashboardURL, workflow.GetOrganization(), attestationResult.Digest)

	action.Logger.Info().Msg("push completed")

	// Save bundle to disk
	if err = action.saveBundle(bundle); err != nil {
		return nil, fmt.Errorf("saving bundle: %w", err)
	}

	// We are done, remove the existing att state
	if err := crafter.Reset(ctx, attestationID); err != nil {
		return nil, err
	}

	return attestationResult, nil
}

func (action *AttestationPush) saveBundle(bundle *protobundle.Bundle) error {
	// Save bundle to disk if requested
	if action.bundlePath != "" {
		bundleJSON, err := encodeBundle(bundle)
		if err != nil {
			return fmt.Errorf("encoding bundle: %w", err)
		}
		action.Logger.Info().Msg(fmt.Sprintf("Storing Sigstore bundle %s", action.bundlePath))
		err = os.WriteFile(action.bundlePath, bundleJSON, 0600)
		if err != nil {
			return fmt.Errorf("writing bundle: %w", err)
		}
	}

	return nil
}

// recordPushEvent records the push event with all the attestation policies of the run. It
// fails when gates block the push and the check is not bypassed. A dry run has no run, so
// its recorder sends nothing.
func recordPushEvent(ctx context.Context, events *runEventRecorder, state *v1.CraftingState, evaluations map[string][]*PolicyEvaluation, bypassPolicyCheck bool) {
	var blocking []string
	if !bypassPolicyCheck {
		blocking = BlockingPolicies(evaluations)
	}

	_ = events.Record(ctx, pushEvent(state, blocking))
}

// BlockingPolicies returns the sorted names of the gated policies with a violation that an
// assessment does not suppress. They block the push unless the check is bypassed.
func BlockingPolicies(evaluations map[string][]*PolicyEvaluation) []string {
	var blocking []string
	for _, evs := range evaluations {
		for _, ev := range evs {
			if !ev.Gate {
				continue
			}
			for _, v := range ev.Violations {
				if !v.Suppress {
					blocking = append(blocking, ev.Name)
					break
				}
			}
		}
	}
	// A policy attached to several materials is one blocking policy
	sort.Strings(blocking)

	return slices.Compact(blocking)
}

func pushToControlPlane(ctx context.Context, conn *grpc.ClientConn, bundle *protobundle.Bundle, workflowRunID string, markVersionAsReleased bool) (string, error) {
	encodedBundle, err := encodeBundle(bundle)
	if err != nil {
		return "", fmt.Errorf("encoding attestation: %w", err)
	}

	client := pb.NewAttestationServiceClient(conn)
	resp, err := client.Store(ctx, &pb.AttestationServiceStoreRequest{
		AttestationBundle:     encodedBundle,
		WorkflowRunId:         workflowRunID,
		MarkVersionAsReleased: &markVersionAsReleased,
	})
	if err != nil {
		return "", fmt.Errorf("storing attestation: %w", err)
	}

	return resp.Result.Digest, nil
}

func encodeBundle(b *protobundle.Bundle) ([]byte, error) {
	return protojson.Marshal(b)
}

func decodeEnvelope(rawEnvelope []byte) (*dsse.Envelope, error) {
	envelope := &dsse.Envelope{}
	if err := json.Unmarshal(rawEnvelope, envelope); err != nil {
		return nil, err
	}

	return envelope, nil
}

// uploadPolicyEvaluationsBundle serializes policy evaluations as a protobuf bundle,
// uploads to CAS, and returns a reference to the uploaded object. The reference
// records the size of the uploaded bytes so readers can decide whether to fetch
// the bundle without asking the CAS how big it is.
// Returns (nil, nil) when there are no evaluations or no uploader.
func uploadPolicyEvaluationsBundle(ctx context.Context, evaluations []*v1.PolicyEvaluation, uploader casclient.Uploader) (*crChainloop.PolicyEvaluationsRef, error) {
	if len(evaluations) == 0 || uploader == nil {
		return nil, nil
	}

	bundle := &v1.PolicyEvaluationBundle{Evaluations: evaluations}
	data, err := protojson.Marshal(bundle)
	if err != nil {
		return nil, fmt.Errorf("marshaling policy evaluation bundle: %w", err)
	}

	sum := sha256.Sum256(data)
	hexDigest := hex.EncodeToString(sum[:])
	digest := "sha256:" + hexDigest

	if _, err := uploader.Upload(ctx, bytes.NewReader(data), "policy-evaluations.json", digest); err != nil {
		return nil, fmt.Errorf("uploading policy evaluation bundle: %w", err)
	}

	return &crChainloop.PolicyEvaluationsRef{
		ResourceDescriptor: &intoto.ResourceDescriptor{
			Name:      "policy-evaluations",
			Digest:    map[string]string{"sha256": hexDigest},
			MediaType: crChainloop.PolicyEvaluationsBundleMediaType,
		},
		SizeBytes: int64(len(data)),
	}, nil
}
