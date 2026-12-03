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
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/chainloop-dev/chainloop/app/cli/internal/token"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/unmarshal"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	clientAPI "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer"
	"github.com/chainloop-dev/chainloop/pkg/attestation/sandboxidentity"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/policies"
	"github.com/rs/zerolog"
)

type AttestationInitOpts struct {
	*ActionsOpts
	DryRun bool
	// Force the initialization and override any existing, in-progress ones.
	// Note that this is only useful when local-based attestation state is configured
	// since it's a protection to make sure you don't override the state by mistake
	Force              bool
	UseRemoteState     bool
	LocalStatePath     string
	CASURI             string
	CASCAPath          string // optional CA certificate for the CAS connection
	ConnectionInsecure bool
}

type AttestationInit struct {
	*ActionsOpts
	dryRun, force      bool
	c                  *crafter.Crafter
	useRemoteState     bool
	casURI             string
	casCAPath          string
	connectionInsecure bool
}

const aiConfigCollectorName = "aiconfig"

// ValidCollectors is the list of known collector names accepted by --collectors.
var ValidCollectors = []string{aiConfigCollectorName}

// ErrAttestationAlreadyExist means that there is an attestation in progress
var ErrAttestationAlreadyExist = errors.New("attestation already initialized")

type ErrRunnerContextNotFound struct {
	RunnerType string
}

func (e ErrRunnerContextNotFound) Error() string {
	return fmt.Sprintf("The contract expects the attestation to be crafted in a runner of type %q but couldn't be detected", e.RunnerType)
}

func NewAttestationInit(cfg *AttestationInitOpts) (*AttestationInit, error) {
	c, err := newCrafter(&newCrafterStateOpts{enableRemoteState: cfg.UseRemoteState, localStatePath: cfg.LocalStatePath}, cfg.CPConnection, crafter.WithLogger(&cfg.Logger), crafter.WithAuthRawToken(cfg.AuthTokenRaw))
	if err != nil {
		return nil, fmt.Errorf("failed to load crafter: %w", err)
	}

	return &AttestationInit{
		ActionsOpts:        cfg.ActionsOpts,
		c:                  c,
		dryRun:             cfg.DryRun,
		force:              cfg.Force,
		useRemoteState:     cfg.UseRemoteState,
		casURI:             cfg.CASURI,
		casCAPath:          cfg.CASCAPath,
		connectionInsecure: cfg.ConnectionInsecure,
	}, nil
}

// returns the attestation ID
type AttestationInitRunOpts struct {
	ContractRevision             int
	ProjectName                  string
	ProjectVersion               string
	UseLatestVersion             bool
	ProjectVersionMarkAsReleased bool
	RequireExistingVersion       bool
	WorkflowName                 string
	NewWorkflowContractRef       string
	// Collectors is a list of additional collector names to enable (e.g. "aiconfig")
	Collectors   []string
	MarkAsLatest *bool
	// PRMode overrides PR/MR auto-detection.
	// nil  → auto-detect from the CI runner environment.
	// true → force PR mode on.
	// false → force PR mode off.
	PRMode *bool
}

func (action *AttestationInit) Run(ctx context.Context, opts *AttestationInitRunOpts) (string, error) {
	if action.dryRun && action.useRemoteState {
		return "", errors.New("remote state is not compatible with dry-run mode")
	}

	// During local initializations we need to make sure if there is already an attestation in progress
	// If it is and we are not "forcing" the initialization, we should return an error
	if !action.useRemoteState && !action.force {
		if initialized, _ := action.c.AlreadyInitialized(ctx, ""); initialized {
			return "", ErrAttestationAlreadyExist
		}
	}

	action.Logger.Debug().Msg("Retrieving attestation definition")
	client := pb.NewAttestationServiceClient(action.CPConnection)

	req := &pb.FindOrCreateWorkflowRequest{
		ProjectName:  opts.ProjectName,
		WorkflowName: opts.WorkflowName,
	}

	// contractRef can be either the name of an existing contract or a file or URL of a contract to be created or updated
	// we'll try to figure out which one of those cases we are dealing with
	if opts.NewWorkflowContractRef != "" {
		raw, err := LoadFileOrURL(opts.NewWorkflowContractRef)
		if err != nil {
			req.ContractName = opts.NewWorkflowContractRef
		} else {
			req.ContractBytes = raw
		}
	}

	// 1 - Find or create the workflow
	workflowsResp, err := client.FindOrCreateWorkflow(ctx, req)
	if err != nil {
		return "", err
	}
	workflow := workflowsResp.GetResult()

	// Show warning if newer contract revision exists
	if opts.ContractRevision > 0 && int32(opts.ContractRevision) < workflow.ContractRevisionLatest {
		action.Logger.Warn().
			Msgf("Newer contract revision available: %d, pinned version: %d", workflow.ContractRevisionLatest, opts.ContractRevision)
	}

	// 2 - Get contract
	contractResp, err := client.GetContract(ctx, &pb.AttestationServiceGetContractRequest{
		ContractRevision: int32(opts.ContractRevision),
		WorkflowName:     opts.WorkflowName,
		ProjectName:      opts.ProjectName,
	})
	if err != nil {
		return "", err
	}

	contractVersion := contractResp.Result.GetContract()
	workflowMeta := &clientAPI.WorkflowMetadata{
		WorkflowId:     workflow.GetId(),
		Name:           workflow.GetName(),
		Project:        workflow.GetProject(),
		Team:           workflow.GetTeam(),
		SchemaRevision: strconv.Itoa(int(contractVersion.GetRevision())),
		ContractName:   workflow.ContractName,
	}

	if opts.ProjectVersion != "" || opts.UseLatestVersion {
		workflowMeta.Version = &clientAPI.ProjectVersion{
			Version:        opts.ProjectVersion,
			MarkAsReleased: opts.ProjectVersionMarkAsReleased,
		}
	}

	action.Logger.Debug().Msg("workflow contract and metadata retrieved from the control plane")

	// Auto discover the runner context and enforce against the one in the contract if needed
	// nolint:staticcheck
	discoveredRunner, err := crafter.DiscoverAndEnforceRunner(contractVersion.GetV1().GetRunner().GetType(), action.dryRun, action.AuthTokenRaw, action.Logger)
	if err != nil {
		return "", ErrRunnerContextNotFound{err.Error()}
	}

	// Resolve PR mode: explicit --pr flag wins, otherwise auto-detect from the
	// CI runner environment. PR mode only tags the attestation with the
	// chainloop.dev/is-pull-request annotation; it does not alter latest
	// promotion (use --mark-latest=false explicitly to skip promotion).
	isPR, err := action.resolvePRMode(ctx, discoveredRunner, opts.PRMode)
	if err != nil {
		action.Logger.Warn().Err(err).Msg("failed to detect PR context")
	}

	// Parse the raw contract to get V2 schema if available
	var schemaV2 *v1.CraftingSchemaV2
	if contractVersion.GetRawContract() != nil {
		schemaV2 = parseContractV2(contractVersion.GetRawContract())
	}

	// Enrich the contract with the materials declared by its attached policy
	// groups, so they show up during attestation. See issue #3222.
	// Only the schema that the crafter will actually store needs enriching: it
	// prefers the V2 schema when present and falls back to V1 otherwise.
	// Done before the control-plane Init below so a policy-group load failure
	// fails fast, before a workflow run is created.
	if schemaV2 != nil {
		err = enrichContractMaterialsV2(ctx, schemaV2, client, &action.Logger)
	} else {
		//nolint:staticcheck // TODO: Migrate to new contract version API
		err = enrichContractMaterials(ctx, contractVersion.GetV1(), client, &action.Logger)
	}
	if err != nil {
		return "", fmt.Errorf("failed to apply materials from policy groups: %w", err)
	}

	var (
		// Identifier of this attestation instance
		attestationID            string
		blockOnPolicyViolation   bool
		policiesAllowedHostnames []string
		enableAIAgentCollector   bool
		skipRunnerEnvVars        bool
		redactedEnvVars          []string
		// Timestamp Authority URL for new attestations
		timestampAuthorityURL, signingCAName string
		uiDashboardURL                       string
	)

	// The identity token of a Chainloop sandbox goes to the control plane, which verifies it
	var sandboxIdentityToken string
	if r, ok := discoveredRunner.(crafter.IdentityRunner); ok {
		sandboxIdentityToken = r.IdentityToken()
	}

	// Init in the control plane if needed including the runner context
	if !action.dryRun {
		runResp, err := client.Init(
			ctx,
			&pb.AttestationServiceInitRequest{
				Runner:           discoveredRunner.ID(),
				JobUrl:           discoveredRunner.RunURI(),
				ContractRevision: int32(opts.ContractRevision),
				// send the workflow name explicitly provided by the user to detect that functional case
				WorkflowName:           opts.WorkflowName,
				ProjectName:            opts.ProjectName,
				ProjectVersion:         opts.ProjectVersion,
				UseLatestVersion:       opts.UseLatestVersion,
				RequireExistingVersion: opts.RequireExistingVersion,
				MarkAsLatest:           opts.MarkAsLatest,
				SandboxIdentity:        sandboxIdentityToken,
			},
		)
		if err != nil {
			return "", err
		}

		result := runResp.GetResult()
		workflowRun := result.GetWorkflowRun()
		workflowMeta.WorkflowRunId = workflowRun.GetId()
		workflowMeta.Organization = result.GetOrganization()
		blockOnPolicyViolation = result.GetBlockOnPolicyViolation()
		policiesAllowedHostnames = result.GetPoliciesAllowedHostnames()
		enableAIAgentCollector = result.GetEnableAiAgentCollector()
		skipRunnerEnvVars = result.GetSkipRunnerEnvVars()
		// the control plane resolves the names for every mode, so they match its push check
		redactedEnvVars = result.GetRedactedEnvVars()
		signingOpts := result.GetSigningOptions()
		timestampAuthorityURL = signingOpts.GetTimestampAuthorityUrl()
		signingCAName = signingOpts.GetSigningCa()
		uiDashboardURL = result.GetUiDashboardUrl()

		if v := workflowMeta.Version; v != nil && workflowRun.GetVersion() != nil {
			v.Version = workflowRun.GetVersion().GetVersion()
			v.Prerelease = workflowRun.GetVersion().GetPrerelease()
		}

		action.Logger.Debug().Str("workflow-run-id", workflowRun.GetId()).Msg("attestation initialized in the control plane")
		attestationID = workflowRun.GetId()

		if sandboxIdentityToken != "" {
			action.applySandboxIdentity(ctx, discoveredRunner, sandboxIdentityToken, result.GetSandboxIdentity(), workflowRun.GetWorkflow())
		}
	}

	// Get CAS credentials for PR metadata upload
	var casBackend = &casclient.CASBackend{Name: "not-set"}
	var casBackendInfo *clientAPI.Attestation_CASBackend
	if !action.dryRun && attestationID != "" {
		var connectionCloserFn func() error
		casBackendInfo, connectionCloserFn, err = getCASBackend(ctx, client, attestationID, action.casCAPath, action.casURI, action.connectionInsecure, action.Logger, casBackend, action.CLIVersion)
		if err != nil {
			// We don't want to fail the attestation initialization if CAS setup fails, it's a best-effort feature for PR/MR metadata
			action.Logger.Warn().Err(err).Msg("unexpected error getting CAS backend")
		}
		if connectionCloserFn != nil {
			// nolint: errcheck
			defer connectionCloserFn()
		}
	}

	var authInfo *clientAPI.Attestation_Auth
	if action.AuthTokenRaw != "" {
		authInfo, err = extractAuthInfo(action.AuthTokenRaw)
		if err != nil {
			// Do not fail since we might be using federated auth for which we do can't extract info yet
			action.Logger.Warn().Msgf("can't extract info for the auth token: %v", err)
		}
	}

	// Initialize the local attestation crafter
	// NOTE: important to run this initialization here since workflowMeta is populated
	// with the workflowRunId that comes from the control plane
	initOpts := &crafter.InitOpts{
		WfInfo: workflowMeta,
		//nolint:staticcheck // TODO: Migrate to new contract version API
		SchemaV1:                 contractVersion.GetV1(),
		SchemaV2:                 schemaV2,
		DryRun:                   action.dryRun,
		AttestationID:            attestationID,
		Runner:                   discoveredRunner,
		BlockOnPolicyViolation:   blockOnPolicyViolation,
		PoliciesAllowedHostnames: policiesAllowedHostnames,
		SkipRunnerEnvVars:        skipRunnerEnvVars,
		RedactedEnvVars:          redactedEnvVars,
		SigningOptions: &crafter.SigningOpts{
			TimestampAuthorityURL: timestampAuthorityURL,
			SigningCAName:         signingCAName,
		},
		Auth:           authInfo,
		CASBackend:     casBackendInfo,
		Logger:         &action.Logger,
		UIDashboardURL: uiDashboardURL,
		PRMode:         isPR,
	}

	if err := action.c.Init(ctx, initOpts); err != nil {
		return "", err
	}

	// gate: false can not relax organization or contract enforcement (R-006)
	if msg := ignoredGateOptOutsWarning(action.c.CraftingState.CraftingState); msg != "" {
		action.Logger.Warn().Msg(msg)
	}

	// Load the env variables both the system populated and the user predefined ones
	if err := action.c.ResolveEnvVars(ctx, attestationID); err != nil {
		if action.dryRun {
			return "", nil
		}

		_ = action.c.Reset(ctx, attestationID)
		return "", err
	}

	// Register and run auto-discovery collectors
	// PR metadata is always collected; other collectors are opt-in via --collectors flag or org settings
	collectors := []crafter.Collector{crafter.NewPRMetadataCollector(discoveredRunner)}
	aiConfigRequested := slices.Contains(opts.Collectors, aiConfigCollectorName)
	for _, name := range opts.Collectors {
		switch name {
		case aiConfigCollectorName:
			collectors = append(collectors, crafter.NewAIAgentConfigCollector())
		default:
			action.Logger.Warn().Str("collector", name).Msg("unknown collector, skipping")
		}
	}
	// Auto-enable AI agent config collector if the org setting is on and not already requested via CLI flag
	if enableAIAgentCollector && !aiConfigRequested {
		action.Logger.Debug().Msg("auto-enabling AI agent config collector from org setting")
		collectors = append(collectors, crafter.NewAIAgentConfigCollector())
	}
	action.c.RegisterCollectors(collectors...)
	action.c.RunCollectors(ctx, attestationID, casBackend)

	// Evaluate attestation-level policies at init phase
	attClient := pb.NewAttestationServiceClient(action.CPConnection)
	r, err := renderer.NewAttestationRenderer(action.c.CraftingState, attClient, "", "", nil, renderer.WithLogger(action.Logger))
	if err != nil {
		return "", fmt.Errorf("creating attestation renderer: %w", err)
	}

	statement, err := r.RenderStatement(ctx)
	if err != nil {
		return "", fmt.Errorf("rendering statement: %w", err)
	}

	if err := action.c.EvaluateAttestationPolicies(ctx, attestationID, statement, policies.EvalPhaseInit); err != nil {
		return "", fmt.Errorf("evaluating attestation policies: %w", err)
	}

	// Progress events are best effort, they never stop the attestation. The start of the
	// timeline holds the init policy results, then come the materials that collectors added.
	events := newRunEventRecorder(action.CPConnection, attestationID, action.Logger)
	_ = events.Record(ctx, attestationStartedEvent(action.c.CraftingState.CraftingState, action.useRemoteState, action.CLIVersion))
	for _, ev := range collectedMaterialEvents(action.c, action.Logger) {
		_ = events.Record(ctx, ev)
	}

	return attestationID, nil
}

// enrichContractMaterials augments a V1 contract schema with the materials
// declared by its attached policy groups.
// ignoredGateOptOutsWarning returns a message that names the `gate: false`
// settings that have no effect, or an empty string when there are none.
func ignoredGateOptOutsWarning(state *clientAPI.CraftingState) string {
	ignored := state.IgnoredGateOptOuts()
	if len(ignored) == 0 {
		return ""
	}

	return fmt.Sprintf("gate: false has no effect on %s because policies are enforced by the %s, and enforcement cannot be relaxed",
		strings.Join(ignored, ", "), state.PolicyEnforcementSource())
}

func enrichContractMaterials(ctx context.Context, schema *v1.CraftingSchema, client pb.AttestationServiceClient, logger *zerolog.Logger) error {
	merged, err := mergePolicyGroupMaterials(ctx, schema.GetPolicyGroups(), schema.GetMaterials(), client, logger)
	if err != nil {
		return err
	}

	schema.Materials = merged

	return nil
}

// enrichContractMaterialsV2 augments a V2 contract schema with the materials
// declared by its attached policy groups. The V2 schema is the one stored in
// the crafting state (and thus surfaced during `attestation status`/`add`)
// whenever it is present, so it must be enriched too. See issue #3222.
func enrichContractMaterialsV2(ctx context.Context, schema *v1.CraftingSchemaV2, client pb.AttestationServiceClient, logger *zerolog.Logger) error {
	spec := schema.GetSpec()
	if spec == nil {
		return nil
	}

	merged, err := mergePolicyGroupMaterials(ctx, spec.GetPolicyGroups(), spec.GetMaterials(), client, logger)
	if err != nil {
		return err
	}

	spec.Materials = merged

	return nil
}

// mergePolicyGroupMaterials returns the contract materials augmented with the
// materials contributed by the attached policy groups. Materials already
// declared in the contract take precedence and are not duplicated.
func mergePolicyGroupMaterials(ctx context.Context, policyGroups []*v1.PolicyGroupAttachment, materials []*v1.CraftingSchema_Material, client pb.AttestationServiceClient, logger *zerolog.Logger) ([]*v1.CraftingSchema_Material, error) {
	for _, pgAtt := range policyGroups {
		group, _, err := policies.LoadPolicyGroup(ctx, pgAtt, &policies.LoadPolicyGroupOptions{
			Client: client,
			Logger: logger,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to load policy group: %w", err)
		}
		logger.Debug().Msgf("adding materials from policy group '%s'", group.GetMetadata().GetName())

		toAdd, err := getGroupMaterialsToAdd(group, pgAtt, materials, logger)
		if err != nil {
			return nil, err
		}
		materials = append(materials, toAdd...)
	}

	return materials, nil
}

// merge existing materials with group ones, taking the contract's one in case of conflict
func getGroupMaterialsToAdd(group *v1.PolicyGroup, pgAtt *v1.PolicyGroupAttachment, fromContract []*v1.CraftingSchema_Material, logger *zerolog.Logger) ([]*v1.CraftingSchema_Material, error) {
	toAdd := make([]*v1.CraftingSchema_Material, 0)
	for _, groupMaterial := range group.GetSpec().GetPolicies().GetMaterials() {
		// if material has no name, it's not enforced
		if groupMaterial.GetName() == "" {
			continue
		}

		// apply bindings if needed
		csm, err := groupMaterialToCraftingSchemaMaterial(groupMaterial, group, pgAtt, logger)
		if err != nil {
			return nil, err
		}
		// skip if interpolated material name is still empty
		if csm.GetName() == "" {
			continue
		}

		// If the material is already declared in the contract, keep the contract
		// definition and don't add a duplicate. Declaring the same material in
		// both the contract and a policy group is a legitimate, expected case, so
		// it's merged silently when the definitions are compatible; we only warn
		// when the types genuinely conflict.
		ignore := false
		for _, mat := range fromContract {
			if mat.GetName() != csm.GetName() {
				continue
			}
			ignore = true
			if mat.GetType() != csm.GetType() {
				logger.Warn().Msgf("material '%s' is declared in both the contract (%s) and policy group '%s' (%s); using the contract definition",
					mat.GetName(), mat.GetType(), group.GetMetadata().GetName(), csm.GetType())
			}
			break
		}
		if !ignore {
			toAdd = append(toAdd, csm)
		}
	}

	return toAdd, nil
}

// translates materials and interpolates material names
func groupMaterialToCraftingSchemaMaterial(gm *v1.PolicyGroup_Material, group *v1.PolicyGroup, pgAtt *v1.PolicyGroupAttachment, logger *zerolog.Logger) (*v1.CraftingSchema_Material, error) {
	// Validates and computes arguments
	args, err := policies.ComputeArguments(group.GetMetadata().GetName(), group.GetSpec().GetInputs(), pgAtt.GetWith(), nil, logger)
	if err != nil {
		return nil, err
	}

	// Apply arguments as interpolations for materials
	gm, err = policies.InterpolateGroupMaterial(gm, args)
	if err != nil {
		return nil, err
	}

	return &v1.CraftingSchema_Material{
		Type:     gm.Type,
		Name:     gm.Name,
		Optional: gm.Optional,
	}, nil
}

// applySandboxIdentity authenticates the runner when its identity token verified in the control
// plane, and verifies against the trusted root of the control plane (R-004, R-005). A token that
// does not verify is the same as no token, so the attestation goes on with a runner that is not
// authenticated and has no platform data. The CLI logs the reason (D-011).
func (action *AttestationInit) applySandboxIdentity(ctx context.Context, runner crafter.SupportedRunner, raw string, cpResult *pb.AttestationServiceInitResponse_SandboxIdentityResult, wf *pb.WorkflowItem) {
	identityRunner, ok := runner.(crafter.IdentityRunner)
	if !ok {
		return
	}

	// A control plane that does not know the identity returns no result
	if !cpResult.GetVerified() {
		reason := cpResult.GetReason()
		if reason == "" {
			reason = "the control plane did not verify it"
		}

		action.Logger.Warn().Str("reason", reason).Msg("the sandbox identity did not verify, the runner is not authenticated")
		return
	}

	id, err := action.verifySandboxIdentity(ctx, raw, wf)
	if err != nil {
		action.Logger.Warn().Err(err).Msg("the sandbox identity did not verify, the runner is not authenticated")
		return
	}

	identityRunner.SetVerifiedIdentity(id)
	action.Logger.Debug().Str("sandbox-run", id.Claims.SandboxRun).Msg("sandbox identity verified")
}

// verifySandboxIdentity verifies the identity token against the trusted root of the control plane,
// for the workflow of the attestation.
func (action *AttestationInit) verifySandboxIdentity(ctx context.Context, raw string, wf *pb.WorkflowItem) (*sandboxidentity.Identity, error) {
	trResp, err := pb.NewSigningServiceClient(action.CPConnection).GetTrustedRoot(ctx, &pb.GetTrustedRootRequest{})
	if err != nil {
		return nil, fmt.Errorf("getting the trusted root: %w", err)
	}

	tr, err := trustedRootPbToVerifier(trResp)
	if err != nil {
		return nil, fmt.Errorf("loading the trusted root: %w", err)
	}

	return sandboxidentity.Verify(raw, tr, &sandboxidentity.Expected{ProjectID: wf.GetProjectId(), WorkflowID: wf.GetId()})
}

func extractAuthInfo(authToken string) (*clientAPI.Attestation_Auth, error) {
	if authToken == "" {
		return nil, errors.New("empty token")
	}

	parsed, err := token.Parse(authToken)
	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}

	if parsed == nil {
		return nil, errors.New("could not determine auth type from token")
	}

	return &clientAPI.Attestation_Auth{
		Type:    parsed.TokenType,
		Id:      parsed.ID,
		Name:    parsed.Name,
		Subject: parsed.Subject,
	}, nil
}

// parseContractV2 attempts to parse a raw contract as V2 schema
func parseContractV2(rawContract *pb.WorkflowContractVersionItem_RawBody) *v1.CraftingSchemaV2 {
	if rawContract == nil {
		return nil
	}

	rawFormat := func() unmarshal.RawFormat {
		switch rawContract.GetFormat() {
		case pb.WorkflowContractVersionItem_RawBody_FORMAT_JSON:
			return unmarshal.RawFormatJSON
		case pb.WorkflowContractVersionItem_RawBody_FORMAT_YAML:
			return unmarshal.RawFormatYAML
		case pb.WorkflowContractVersionItem_RawBody_FORMAT_CUE:
			return unmarshal.RawFormatCUE
		default:
			return unmarshal.RawFormatYAML
		}
	}()

	schemaV2 := &v1.CraftingSchemaV2{}
	if err := unmarshal.FromRaw(rawContract.GetBody(), rawFormat, schemaV2, true); err != nil {
		// If V2 parsing fails, return nil
		return nil
	}

	return schemaV2
}

// resolvePRMode determines the final PR mode value.
// If override is non-nil it wins (explicit --pr flag); otherwise the CI runner
// environment is auto-detected via DetectPRContext.
func (action *AttestationInit) resolvePRMode(ctx context.Context, runner crafter.SupportedRunner, override *bool) (bool, error) {
	if override != nil {
		return *override, nil
	}

	detected, _, err := crafter.DetectPRContext(ctx, runner)
	if err != nil {
		return false, err
	}
	return detected, nil
}
