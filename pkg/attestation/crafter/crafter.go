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

package crafter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"buf.build/go/protovalidate"
	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/internal/ociauth"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners/commitverification"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/policies"
	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/storer"
	"github.com/google/go-containerregistry/pkg/authn"
	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// StateManager is an interface for managing the state of the crafting process
type StateManager interface {
	// Check if the state is already initialized
	Initialized(ctx context.Context, key string) (bool, error)
	// Write the state to the manager backend
	Write(ctx context.Context, key string, state *VersionedCraftingState) error
	// Read the state from the manager backend
	Read(ctx context.Context, key string, state *VersionedCraftingState) error
	// Reset/Delete the state
	Reset(ctx context.Context, key string) error
	// String returns a string representation of the state manager
	Info(ctx context.Context, key string) string
}

type Crafter struct {
	Logger        *zerolog.Logger
	AuthRawToken  string
	CraftingState *VersionedCraftingState
	Runner        SupportedRunner
	workingDir    string
	stateManager  StateManager
	// Authn is used to authenticate with the OCI registry
	ociRegistryAuth authn.Keychain

	// attestation client is used to load chainloop policies
	attClient v1.AttestationServiceClient

	// noStrictValidation skips strict schema validation
	noStrictValidation bool
	// skipSecretRedaction stores evidence exactly as captured, without stripping
	// secrets out of it first
	skipSecretRedaction bool

	// collectors are auto-discovery collectors that run during attestation init
	collectors []Collector
}

type VersionedCraftingState struct {
	*api.CraftingState
	// This digest is used to verify the integrity of the state during updates
	UpdateCheckSum string
}

var ErrAttestationStateNotLoaded = errors.New("crafting state not loaded")

// AnnotationIsPullRequest is the well-known attestation annotation key that
// marks an attestation as originating from a pull/merge request build.
const AnnotationIsPullRequest = "chainloop.dev/is-pull-request"

type NewOpt func(c *Crafter) error

func WithAuthRawToken(token string) NewOpt {
	return func(c *Crafter) error {
		c.AuthRawToken = token
		return nil
	}
}

func WithLogger(l *zerolog.Logger) NewOpt {
	return func(c *Crafter) error {
		c.Logger = l
		return nil
	}
}

func WithWorkingDirPath(path string) NewOpt {
	return func(c *Crafter) error {
		c.workingDir = path
		return nil
	}
}

func WithOCIAuth(server, username, password string) NewOpt {
	return func(c *Crafter) error {
		k, err := ociauth.NewCredentialsFromRegistry(server, username, password)
		if err != nil {
			return fmt.Errorf("failed to load OCI credentials: %w", err)
		}

		c.ociRegistryAuth = k
		return nil
	}
}

func WithNoStrictValidation(noStrictValidation bool) NewOpt {
	return func(c *Crafter) error {
		c.noStrictValidation = noStrictValidation
		return nil
	}
}

// WithSkipSecretRedaction disables the redaction of secrets from evidence that
// supports it, storing the content exactly as captured. The bypass is recorded
// in the attestation so a policy can reject it.
func WithSkipSecretRedaction(skipSecretRedaction bool) NewOpt {
	return func(c *Crafter) error {
		c.skipSecretRedaction = skipSecretRedaction
		return nil
	}
}

// WorkingDir returns the working directory used for file discovery.
func (c *Crafter) WorkingDir() string {
	return c.workingDir
}

// RegisterCollectors resets collectors to be run during attestation init.
func (c *Crafter) RegisterCollectors(collectors ...Collector) {
	c.collectors = collectors
}

// RunCollectors executes all registered collectors best-effort.
// Failures are logged but never propagated.
func (c *Crafter) RunCollectors(ctx context.Context, attestationID string, casBackend *casclient.CASBackend) {
	if err := c.LoadCraftingState(ctx, attestationID); err != nil {
		c.Logger.Warn().Err(err).Msg("failed to reload crafting state before running collectors")
		return
	}

	for _, collector := range c.collectors {
		if err := collector.Collect(ctx, c, attestationID, casBackend); err != nil {
			c.Logger.Warn().Err(err).Str("collector", collector.ID()).Msg("collector failed")
		}
	}

	// Always reload state after collectors to ensure the digest is in sync with the server.
	// Collectors persist changes via Write(), but old servers don't return the new digest
	// in Save responses, leaving the client-side UpdateCheckSum stale.
	// Reloading via Read() fetches the authoritative digest regardless of server version.
	if err := c.LoadCraftingState(ctx, attestationID); err != nil {
		c.Logger.Warn().Err(err).Msg("failed to reload crafting state after running collectors")
	}
}

// Create a completely new crafter
func NewCrafter(stateManager StateManager, attClient v1.AttestationServiceClient, opts ...NewOpt) (*Crafter, error) {
	noopLogger := zerolog.Nop()

	cw, _ := os.Getwd()
	c := &Crafter{
		Logger:       &noopLogger,
		workingDir:   cw,
		stateManager: stateManager,
		// By default we authenticate with the current user's keychain (i.e ~/.docker/config.json)
		ociRegistryAuth: authn.DefaultKeychain,
		attClient:       attClient,
	}

	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}

	return c, nil
}

type InitOpts struct {
	// Control plane workflow metadata
	WfInfo *api.WorkflowMetadata
	// already marshaled schema
	SchemaV1 *schemaapi.CraftingSchema
	// already marshaled schema
	SchemaV2 *schemaapi.CraftingSchemaV2
	// do not record, upload or push attestation
	DryRun bool
	// Identifier of the attestation state
	AttestationID string
	Runner        SupportedRunner
	// fail the attestation if policy evaluation fails
	BlockOnPolicyViolation bool
	// Signing options
	SigningOptions *SigningOpts
	// Authentication token
	Auth *api.Attestation_Auth
	// array of hostnames that are allowed to be used in the policies
	PoliciesAllowedHostnames []string
	// opt out of storing the environment variables automatically discovered by the CI runner
	SkipRunnerEnvVars bool
	// names of the env vars to redact, resolved by the control plane from the org setting
	RedactedEnvVars []string
	// replace the head commit author and the PR/MR author and reviewer logins with a placeholder
	PIIRedaction bool
	// CAS backend information
	CASBackend *api.Attestation_CASBackend
	// UIDashboardURL is the base URL to build the attestation view link
	UIDashboardURL string
	// Logger for verification logging
	Logger *zerolog.Logger
	// PRMode indicates the attestation is running in pull/merge request mode.
	// When true, the well-known annotation chainloop.dev/is-pull-request=true
	// is set on the attestation so downstream consumers can detect PR-originated
	// attestations.
	PRMode bool
}

type SigningOpts struct {
	// Timestamp Authority to use
	TimestampAuthorityURL string
	// Signing CA name
	SigningCAName string
}

// Init initializes the crafter with a remote or local schema
func (c *Crafter) Init(ctx context.Context, opts *InitOpts) error {
	if opts.SchemaV1 == nil && opts.SchemaV2 == nil {
		return errors.New("schema is nil")
	} else if opts.WfInfo == nil {
		return errors.New("workflow metadata is nil")
	}

	return c.initCraftingStateFile(ctx, opts)
}

func (c *Crafter) AlreadyInitialized(ctx context.Context, stateID string) (bool, error) {
	return c.stateManager.Initialized(ctx, stateID)
}

// Initialize the temporary file with the content of the schema
func (c *Crafter) initCraftingStateFile(ctx context.Context, opts *InitOpts) error {
	// Generate Crafting state
	state, err := initialCraftingState(c.workingDir, opts)
	if err != nil {
		return fmt.Errorf("initializing crafting state: %w", err)
	}

	// newState doesn't have a digest to check against
	newState := &VersionedCraftingState{CraftingState: state}
	if err := c.stateManager.Write(ctx, opts.AttestationID, newState); err != nil {
		return fmt.Errorf("failed to persist crafting state: %w", err)
	}

	c.Logger.Debug().Str("state", c.stateManager.Info(ctx, opts.AttestationID)).Msg("created state file")

	return c.LoadCraftingState(ctx, opts.AttestationID)
}

// Reset removes the current crafting state
func (c *Crafter) Reset(ctx context.Context, stateID string) error {
	return c.stateManager.Reset(ctx, stateID)
}

func (c *Crafter) LoadCraftingState(ctx context.Context, attestationID string) error {
	c.Logger.Debug().Str("state", c.stateManager.Info(ctx, attestationID)).Msg("loading state")

	c.CraftingState = &VersionedCraftingState{CraftingState: &api.CraftingState{}}

	if err := c.stateManager.Read(ctx, attestationID, c.CraftingState); err != nil {
		return fmt.Errorf("failed to load crafting state: %w", err)
	}

	// Set runner too
	runnerType := c.CraftingState.GetAttestation().GetRunnerType()
	if runnerType.String() == "" {
		return errors.New("runner type not set in the crafting state")
	}

	c.Runner = NewRunner(runnerType, c.AuthRawToken, c.Logger)
	c.Logger.Debug().Str("state", c.stateManager.Info(ctx, attestationID)).Msg("loaded state")

	return nil
}

type HeadCommit struct {
	// hash of the commit
	Hash string
	// When did the commit happen
	Date time.Time
	// Author of the commit
	AuthorEmail, AuthorName string
	// Commit Message
	Message   string
	Remotes   []*CommitRemote
	Signature string
	// Platform verification (if available)
	PlatformVerification *api.Commit_CommitVerification
}

// redactAuthor replaces the author name, and the email when it is set, with a placeholder
func (h *HeadCommit) redactAuthor() {
	h.AuthorName = envredaction.RedactedValue
	if h.AuthorEmail != "" {
		h.AuthorEmail = envredaction.RedactedValue
	}
}

type CommitRemote struct {
	Name, URL string
}

// toProto maps the head commit to the attestation commit.
func (h *HeadCommit) toProto() *api.Commit {
	commit := &api.Commit{
		Hash:                 h.Hash,
		AuthorEmail:          h.AuthorEmail,
		AuthorName:           h.AuthorName,
		Date:                 timestamppb.New(h.Date),
		Message:              h.Message,
		Signature:            h.Signature,
		PlatformVerification: h.PlatformVerification,
	}

	for _, r := range h.Remotes {
		commit.Remotes = append(commit.Remotes, &api.Commit_Remote{
			Name: r.Name,
			Url:  r.URL,
		})
	}

	return commit
}

// GitRepoHead returns the head commit of the git repository at path, as the
// attestation records it. It returns nil when path is not in a repository or
// the repository has no commit. It makes no network call, so it does no
// platform verification of the commit.
func GitRepoHead(path string, logger *zerolog.Logger) (*api.Commit, error) {
	head, err := gracefulGitRepoHead(path, logger)
	if err != nil || head == nil {
		return nil, err
	}

	return head.toProto(), nil
}

// Returns the current directory git commit hash if possible
// If we are not in a git repo it will return an empty string
func gracefulGitRepoHead(path string, logger *zerolog.Logger) (*HeadCommit, error) {
	if logger == nil {
		l := zerolog.Nop()
		logger = &l
	}

	repo, err := git.PlainOpenWithOptions(path, &git.PlainOpenOptions{
		DetectDotGit: true,
	})

	if err != nil {
		// go-git v5.17.0 introduced strict extension validation (go-git/go-git#1861)
		// that rejects repos with extensions it doesn't fully support (e.g. worktreeConfig).
		// Degrade gracefully instead of failing the attestation.
		if errors.Is(err, git.ErrRepositoryNotExists) ||
			errors.Is(err, git.ErrUnsupportedExtensionRepositoryFormatVersion) ||
			errors.Is(err, git.ErrUnknownExtension) ||
			errors.Is(err, git.ErrUnsupportedRepositoryFormatVersion) {
			return nil, nil
		}

		return nil, fmt.Errorf("opening repository: %w", err)
	}

	defer releaseGitDescriptors(repo, logger)

	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("finding repo head: %w", err)
	}

	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil, fmt.Errorf("finding head commit: %w", err)
	}

	c := &HeadCommit{
		Hash:        commit.Hash.String(),
		AuthorEmail: commit.Author.Email,
		AuthorName:  commit.Author.Name,
		Date:        commit.Author.When,
		Message:     commit.Message,
		Remotes:     make([]*CommitRemote, 0),
		Signature:   commit.Signature,
	}

	remotes, err := repo.Remotes()
	if err != nil {
		return nil, fmt.Errorf("getting remotes: %w", err)
	}

	for _, r := range remotes {
		if err := r.Config().Validate(); err != nil {
			continue
		}

		remoteURI, err := sanitizeRemoteURL(r.Config().URLs[0])
		if err != nil {
			return nil, fmt.Errorf("sanitizing remote url: %w", err)
		}

		c.Remotes = append(c.Remotes, &CommitRemote{
			Name: r.Config().Name,
			URL:  remoteURI,
		})
	}

	return c, nil
}

// releaseGitDescriptors closes the packfile descriptors go-git keeps open after
// a read. Since go-git v6.0.0-alpha.5 every PlainOpen* call builds its own
// 256-entry descriptor pool holding roughly 3 descriptors per packfile
// (.pack/.idx/.rev). Those are released only on LRU eviction, which never fires
// below 256 entries, so without this call they stay open for the lifetime of the
// process. Descriptors reopen lazily, so the repository remains usable
// afterwards.
func releaseGitDescriptors(repo *git.Repository, logger *zerolog.Logger) {
	releaser, ok := repo.Storer.(storer.IdleReleaser)
	if !ok {
		return
	}

	if err := releaser.CloseIdleDescriptors(); err != nil && logger != nil {
		logger.Debug().Err(err).Msg("releasing git pack descriptors")
	}
}

// Clear any basic auth credentials from the remote URL
func sanitizeRemoteURL(remoteURL string) (string, error) {
	uri, err := url.Parse(remoteURL)
	if err != nil {
		// check if it's a valid git@ url
		if strings.HasPrefix(remoteURL, "git@") {
			return remoteURL, nil
		}

		return "", fmt.Errorf("parsing remote url: %w", err)
	}

	// clear basic auth credentials
	uri.User = nil
	return uri.String(), nil
}

func initialCraftingState(cwd string, opts *InitOpts) (*api.CraftingState, error) {
	if opts.WfInfo == nil || opts.Runner == nil || (opts.SchemaV1 == nil && opts.SchemaV2 == nil) {
		return nil, errors.New("required init options not provided")
	}
	// Get git commit hash
	headCommit, err := gracefulGitRepoHead(cwd, opts.Logger)
	if err != nil {
		return nil, fmt.Errorf("getting git commit hash: %w", err)
	}

	// In CI environments that create synthetic merge commits (e.g., GitHub Actions
	// pull_request events), the local HEAD points to the merge commit instead of
	// the actual PR branch head. Override the hash (and metadata when available)
	// from the CI event payload so the attestation references the correct SHA.
	// See chainloop-dev/chainloop#3064.
	if headCommit != nil && opts.Runner != nil && opts.Runner.ID() == schemaapi.CraftingSchema_Runner_GITHUB_ACTION {
		if actualSHA := resolveGitHubPRHeadSHA(); actualSHA != "" && actualSHA != headCommit.Hash {
			overrideHeadWithPRCommit(headCommit, cwd, actualSHA, opts.Logger)
		}
	}

	var headCommitP *api.Commit
	if headCommit != nil {
		// Attempt platform verification
		if opts.Runner != nil {
			headCommit.PlatformVerification = verifyCommitWithPlatform(headCommit, opts.Runner, opts.Logger)
		}

		// Redact only after the platform verification, which needs the real commit
		if opts.PIIRedaction {
			headCommit.redactAuthor()
		}

		headCommitP = headCommit.toProto()
	}

	var tsURL, caName string
	if opts.SigningOptions != nil {
		tsURL = opts.SigningOptions.TimestampAuthorityURL
		caName = opts.SigningOptions.SigningCAName
	}

	// Generate Crafting state
	craftingState := &api.CraftingState{
		Attestation: &api.Attestation{
			InitializedAt: timestamppb.New(time.Now()),
			Workflow:      opts.WfInfo,
			RunnerType:    opts.Runner.ID(),
			RunnerUrl:     opts.Runner.RunURI(),
			Head:          headCommitP,
			SigningOptions: &api.Attestation_SigningOptions{
				TimestampAuthorityUrl: tsURL,
				SigningCa:             caName,
			},
			RunnerEnvironment: &api.RunnerEnvironment{
				WorkflowFilePath: opts.Runner.WorkflowFilePath(),
				Environment:      opts.Runner.Environment().String(),
				Authenticated:    opts.Runner.IsAuthenticated(),
				Type:             opts.Runner.ID(),
				Url:              opts.Runner.RunURI(),
			},
			Auth:                     opts.Auth,
			PoliciesAllowedHostnames: opts.PoliciesAllowedHostnames,
			SkipRunnerEnvVars:        opts.SkipRunnerEnvVars,
			RedactedEnvVars:          opts.RedactedEnvVars,
			PiiRedaction:             opts.PIIRedaction,
			CasBackend:               opts.CASBackend,
		},
		DryRun:         opts.DryRun,
		UiDashboardUrl: opts.UIDashboardURL,
	}

	// Tag PR-mode attestations with a well-known annotation so downstream
	// consumers (e.g. findings processing) can detect and skip them.
	if opts.PRMode {
		if craftingState.Attestation.Annotations == nil {
			craftingState.Attestation.Annotations = make(map[string]string)
		}
		craftingState.Attestation.Annotations[AnnotationIsPullRequest] = "true"
	}

	// Set the appropriate schema
	if opts.SchemaV2 != nil {
		craftingState.Schema = &api.CraftingState_SchemaV2{
			SchemaV2: opts.SchemaV2,
		}
	} else {
		craftingState.Schema = &api.CraftingState_InputSchema{
			InputSchema: opts.SchemaV1,
		}
	}

	// Enforcement only tightens: the contract can turn it on, but not off
	craftingState.Attestation.BlockOnPolicyViolation = opts.BlockOnPolicyViolation || craftingState.GetPolicies().GetGate()

	return craftingState, nil
}

// ResolveEnvVars will iterate on the env vars in the allow list and resolve them from the system context
// strict indicates if it should fail if any env variable can not be found
func (c *Crafter) ResolveEnvVars(ctx context.Context, attestationID string) error {
	if err := c.requireStateLoaded(); err != nil {
		return err
	}

	// Runner specific environment variables
	c.Logger.Debug().Str("runnerType", c.Runner.ID().String()).Msg("loading runner specific env variables")
	if !c.Runner.CheckEnv() {
		errorStr := fmt.Sprintf("couldn't detect the environment %q. Is the crafting process happening in the target env?", c.Runner.ID().String())
		return fmt.Errorf("%s - %w", errorStr, ErrRunnerContextNotFound)
	}

	// The org can opt out of storing the environment variables that the runner discovers
	// automatically. The contract's env allow list below is still honored since it is an
	// explicit, user-defined opt-in.
	var outputEnvVars map[string]string
	if c.CraftingState.GetAttestation().GetSkipRunnerEnvVars() {
		c.Logger.Debug().Str("runnerType", c.Runner.ID().String()).Msg("skipping automatically discovered runner env variables")
		outputEnvVars = make(map[string]string)
	} else {
		// Workflow run environment variables
		varNames := make([]string, len(c.Runner.ListEnvVars()))
		for index, envVarDef := range c.Runner.ListEnvVars() {
			varNames[index] = envVarDef.Name
		}
		c.Logger.Debug().Str("runnerType", c.Runner.ID().String()).Strs("variables", varNames).Msg("list of env variables to automatically extract")

		var errs []*error
		outputEnvVars, errs = c.Runner.ResolveEnvVars()
		if len(errs) > 0 {
			var combinedErrs string
			for _, err := range errs {
				combinedErrs += (*err).Error() + "\n"
			}
			return fmt.Errorf("error while resolving runner environment variables: %s", combinedErrs)
		}
	}

	// User-defined environment vars
	envAllowList := c.CraftingState.GetEnvAllowList()
	if len(envAllowList) > 0 {
		c.Logger.Debug().Strs("allowList", envAllowList).Msg("loading env variables")
	}
	for _, want := range envAllowList {
		val := os.Getenv(want)
		if val != "" {
			outputEnvVars[want] = val
		} else {
			return fmt.Errorf("required env variables not present %q", want)
		}
	}

	// The org can redact the values of some variables. It applies to both the runner
	// and the contract variables, so a contract cannot bring back a redacted value.
	// The control plane resolves the names, so they match the ones it checks at push.
	envredaction.Apply(outputEnvVars, c.CraftingState.GetAttestation().GetRedactedEnvVars())

	// Resolve runner information
	c.resolveRunnerInfo()

	c.CraftingState.Attestation.EnvVars = outputEnvVars

	if err := c.stateManager.Write(ctx, attestationID, c.CraftingState); err != nil {
		return fmt.Errorf("failed to persist crafting state: %w", err)
	}

	return nil
}

func (c *Crafter) resolveRunnerInfo() {
	c.CraftingState.Attestation.RunnerEnvironment = &api.RunnerEnvironment{
		Environment:      c.Runner.Environment().String(),
		Authenticated:    c.Runner.IsAuthenticated(),
		WorkflowFilePath: c.Runner.WorkflowFilePath(),
		Type:             c.Runner.ID(),
		Url:              c.Runner.RunURI(),
	}
}

// AddOpt customizes a material add operation.
type AddOpt func(*addOpts)

type addOpts struct {
	// runtimeInputs holds policy input values supplied at runtime (e.g. sourced
	// from a file via --policy-input-from-file). They are merged additively onto
	// the contract arguments when evaluating the standalone material policies,
	// either globally or scoped to a specific policy.
	runtimeInputs *policies.RuntimeInputs
	// recordSourceArchive, when set on an archive explode, also records the
	// source archive as an EVIDENCE material cross-linked with the exploded
	// materials, within the same atomic add.
	recordSourceArchive bool
	// replace allows overwriting a material that already exists in the
	// attestation with the same name. Without it, such an add fails.
	replace bool
}

// ErrMaterialAlreadyExists is returned when a material is added with a name
// that is already present in the attestation and WithReplace is not set.
var ErrMaterialAlreadyExists = errors.New("material already exists in the attestation")

// WithReplace sets whether the add can overwrite a material that already
// exists in the attestation with the same name.
func WithReplace(replace bool) AddOpt {
	return func(o *addOpts) {
		o.replace = replace
	}
}

// WithSourceArchiveEvidence makes an archive explode also record the source
// archive once as an EVIDENCE material, cross-linked with every exploded
// material, in the same atomic add.
func WithSourceArchiveEvidence() AddOpt {
	return func(o *addOpts) {
		o.recordSourceArchive = true
	}
}

// WithRuntimeInputs supplies policy input values that are merged additively onto
// the contract arguments when evaluating the standalone material policies for
// this add. Used by --policy-input-from-file.
func WithRuntimeInputs(inputs *policies.RuntimeInputs) AddOpt {
	return func(o *addOpts) {
		o.runtimeInputs = inputs
	}
}

// AddMaterialContractFree adds a material to the crafting state without checking the contract schema.
// This is useful for adding materials that are not defined in the schema.
// The name of the material is automatically calculated to conform the API contract if not provided.
func (c *Crafter) AddMaterialContractFree(ctx context.Context, attestationID, kind, name, value string, casBackend *casclient.CASBackend, runtimeAnnotations map[string]string, opts ...AddOpt) (*api.Attestation_Material, error) {
	if err := c.requireStateLoaded(); err != nil {
		return nil, fmt.Errorf("adding materials outisde the contract: %w", err)
	}

	// 1 - Try to parse incoming type to a known kind
	m := schemaapi.CraftingSchema_Material{Optional: true}
	if val, found := schemaapi.CraftingSchema_Material_MaterialType_value[kind]; found {
		m.Type = schemaapi.CraftingSchema_Material_MaterialType(val)
	} else {
		return nil, fmt.Errorf("%q kind not found. Available options are %q", kind, schemaapi.ListAvailableMaterialKind())
	}

	// 2 - Set the name of the material if provided
	m.Name = name
	if m.Name == "" {
		// 2.1 - Generate a random name for the material since it was not provided
		m.Name = fmt.Sprintf("material-%d", time.Now().UnixNano())
	}

	// 3 - Craft resulting material
	return c.addMaterial(ctx, &m, attestationID, value, casBackend, runtimeAnnotations, opts...)
}

// AddMaterialFromContract adds a material to the crafting state checking the incoming materials is
// in the schema and has not been set yet
func (c *Crafter) AddMaterialFromContract(ctx context.Context, attestationID, key, value string, casBackend *casclient.CASBackend, runtimeAnnotations map[string]string, opts ...AddOpt) (*api.Attestation_Material, error) {
	if err := c.requireStateLoaded(); err != nil {
		return nil, fmt.Errorf("adding materials outisde from contract: %w", err)
	}

	// 1 - Check if the material to be added is in the schema
	var m *schemaapi.CraftingSchema_Material
	for _, d := range c.CraftingState.GetMaterials() {
		if d.Name == key {
			m = d
		}
	}

	if m == nil {
		return nil, fmt.Errorf("material with id %q not found in the schema", key)
	}

	// 2 - Craft resulting material. addMaterial rejects it if it has already been set.
	return c.addMaterial(ctx, m, attestationID, value, casBackend, runtimeAnnotations, opts...)
}

// IsMaterialInContract checks if the material is in the contract schema
func (c *Crafter) IsMaterialInContract(key string) bool {
	if err := c.requireStateLoaded(); err != nil {
		return false
	}

	for _, d := range c.CraftingState.GetMaterials() {
		if d.Name == key {
			return true
		}
	}

	return false
}

// AddMaterialContactFreeWithAutoDetectedKind adds a material to the crafting state checking the incoming material matches any of the
// supported types in validation order. If the material is not found it will return an error.
func (c *Crafter) AddMaterialContactFreeWithAutoDetectedKind(ctx context.Context, attestationID, name, value string, casBackend *casclient.CASBackend, runtimeAnnotations map[string]string, opts ...AddOpt) (*api.Attestation_Material, error) {
	for _, kind := range schemaapi.CraftingMaterialInValidationOrder {
		m, err := c.AddMaterialContractFree(ctx, attestationID, kind.String(), name, value, casBackend, runtimeAnnotations, opts...)
		if err == nil {
			return m, nil
		}

		c.Logger.Debug().Err(err).Str("kind", kind.String()).Msg("failed to add material")

		var policyError *policies.PolicyError
		if errors.Is(err, materials.ErrBaseUploadAndCraft) || errors.As(err, &policyError) {
			return nil, err
		}

		if v1.IsAttestationStateErrorConflict(err) || errors.Is(err, ErrMaterialAlreadyExists) {
			return nil, err
		}

		// Proto-validation errors (e.g. invalid material name) are schema-level
		// failures, not kind mismatches. Stop probing immediately so the real
		// error is surfaced to the user instead of being masked by the loop.
		var valErr *protovalidate.ValidationError
		if errors.As(err, &valErr) {
			return nil, err
		}
	}

	return nil, errors.New("failed to auto-discover material kind")
}

// stageMaterial crafts a material into the in-memory crafting state WITHOUT
// persisting it. Callers must call stateManager.Write to commit. Splitting the
// write out lets the archive explode path craft many entries and commit once.
// It fails with ErrMaterialAlreadyExists if a material with the same name is
// already in the attestation, unless WithReplace is set.
func (c *Crafter) stageMaterial(ctx context.Context, m *schemaapi.CraftingSchema_Material, value string, casBackend *casclient.CASBackend, runtimeAnnotations map[string]string, opts ...AddOpt) (*api.Attestation_Material, error) {
	addOptions := &addOpts{}
	for _, opt := range opts {
		opt(addOptions)
	}

	// Check before crafting so that nothing is uploaded for a rejected material.
	_, exists := c.CraftingState.GetAttestation().GetMaterials()[m.Name]
	if exists && !addOptions.replace {
		return nil, fmt.Errorf("%w: %q", ErrMaterialAlreadyExists, m.Name)
	}

	// 3- Craft resulting material
	piiRedaction := c.CraftingState.GetAttestation().GetPiiRedaction()
	crafted, err := materials.Craft(context.Background(), m, value, casBackend, c.ociRegistryAuth, c.Logger, &materials.CraftingOpts{
		NoStrictValidation:  c.noStrictValidation,
		SkipSecretRedaction: c.skipSecretRedaction,
		PIIRedaction:        piiRedaction,
	})
	if err != nil {
		return nil, err
	}
	mt := crafted.Material

	// 4 - Populate annotations from the ones provided at runtime
	// a) we do not allow overriding values that come from the contract
	// b) we allow adding annotations that are not defined in the contract
	for kr, vr := range runtimeAnnotations {
		if mt.Annotations == nil {
			mt.Annotations = make(map[string]string)
		}

		// NOTE: we do not allow overriding values that come from the contract
		if existingVal, existsInContract := mt.Annotations[kr]; existsInContract && existingVal != "" {
			c.Logger.Info().Str("key", vr).Str("annotation", kr).Msg("annotation value is set in the contract, can not be overridden, skipping")
			continue
		}

		mt.Annotations[kr] = vr
	}

	// Only a material crafter sets the PII redaction mark, when it redacts.
	// Without PII redaction, a contract or a runtime annotation cannot set it.
	if !piiRedaction {
		delete(mt.Annotations, api.AnnotationMaterialPIIRedacted)
	}

	// Make sure all the annotation values are now set
	// This is in fact validated below but by manually checking we can provide a better error message
	for k, v := range mt.Annotations {
		var missingAnnotations []string
		if v == "" {
			missingAnnotations = append(missingAnnotations, k)
		}

		if len(missingAnnotations) > 0 {
			return nil, fmt.Errorf("annotations %q required for material %q", missingAnnotations, m.Name)
		}
	}

	if err := protovalidate.Validate(mt); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	// Remove existing policy evaluations for this material
	// since the value might have changed
	c.CraftingState.Attestation.PolicyEvaluations = slices.DeleteFunc(c.CraftingState.Attestation.PolicyEvaluations, func(i *api.PolicyEvaluation) bool {
		return i.MaterialName == m.Name
	})

	projectName, projectVersion := c.projectContext()

	pgv := policies.NewPolicyGroupVerifier(
		c.CraftingState.GetPolicyGroups(),
		c.CraftingState.GetPolicies(),
		c.attClient,
		c.Logger,
		policies.WithAllowedHostnames(c.CraftingState.Attestation.PoliciesAllowedHostnames...),
		policies.WithDefaultGate(c.CraftingState.Attestation.GetBlockOnPolicyViolation()),
		policies.WithProjectContext(projectName, projectVersion),
	)
	// crafted.Content is what a crafter that transformed the artifact scanned and
	// stored (an AI coding session, with any secrets redacted out of it), and it
	// is what the policies must see. Reading the file at value instead would
	// feed user-authored Rego the very secrets redaction removed. nil for every
	// other material, which resolves its content the usual way.
	policyGroupResults, err := pgv.VerifyMaterial(ctx, mt, value, crafted.Content)
	if err != nil {
		return nil, fmt.Errorf("error applying policy groups to material: %w", err)
	}
	c.CraftingState.Attestation.PolicyEvaluations = append(c.CraftingState.Attestation.PolicyEvaluations, policyGroupResults...)

	// log group policy violations
	policies.LogPolicyEvaluations(policyGroupResults, c.Logger)

	// Validate policies. Runtime-supplied inputs (e.g. from
	// --policy-input-from-file) are merged additively onto contract arguments;
	// policy groups deliberately do not receive them.
	pv := policies.NewPolicyVerifier(
		c.CraftingState.GetPolicies(),
		c.attClient,
		c.Logger,
		policies.WithAllowedHostnames(c.CraftingState.Attestation.PoliciesAllowedHostnames...),
		policies.WithDefaultGate(c.CraftingState.Attestation.GetBlockOnPolicyViolation()),
		policies.WithProjectContext(projectName, projectVersion),
		policies.WithRuntimeInputs(addOptions.runtimeInputs),
	)
	policyResults, err := pv.VerifyMaterial(ctx, mt, value, crafted.Content)
	if err != nil {
		return nil, fmt.Errorf("error applying policies to material: %w", err)
	}

	// store policy results
	c.CraftingState.Attestation.PolicyEvaluations = append(c.CraftingState.Attestation.PolicyEvaluations, policyResults...)

	// log policy violations
	policies.LogPolicyEvaluations(policyResults, c.Logger)

	// 5 - Attach it to state
	// Log only here, once the material is replaced: the kind auto-detection
	// calls this once per probed kind, and the failed probes must not log.
	if exists {
		c.Logger.Info().Str("name", m.Name).Msg("material already set, replacing it")
	}
	if c.CraftingState.Attestation.Materials == nil {
		c.CraftingState.Attestation.Materials = map[string]*api.Attestation_Material{m.Name: mt}
	}
	c.CraftingState.Attestation.Materials[m.Name] = mt

	return mt, nil
}

// addMaterial crafts a single material and persists the crafting state.
func (c *Crafter) addMaterial(ctx context.Context, m *schemaapi.CraftingSchema_Material, attestationID, value string, casBackend *casclient.CASBackend, runtimeAnnotations map[string]string, opts ...AddOpt) (*api.Attestation_Material, error) {
	mt, err := c.stageMaterial(ctx, m, value, casBackend, runtimeAnnotations, opts...)
	if err != nil {
		return nil, err
	}

	if err := c.stateManager.Write(ctx, attestationID, c.CraftingState); err != nil {
		return nil, fmt.Errorf("failed to persist crafting state: %w", err)
	}

	c.Logger.Debug().Str("key", m.Name).Msg("added to state")
	return mt, nil
}

// AddMaterialsFromArchive expands an archive and stages every entry as an
// independent material, committing all of them atomically in a single
// stateManager.Write call. If any entry fails, no state is persisted and the
// in-memory materials map is rolled back.
//
// Parameters:
//   - kind: the material type string for every entry (must be a valid
//     CraftingSchema_Material_MaterialType name).
//   - namePrefix: optional prefix prepended to each derived entry name.
//   - archivePath: path to the archive on disk.
//   - format: archive format (ArchiveZip / ArchiveTar / ArchiveTarGz).
//   - limits: guard against zip-bomb expansion.
func (c *Crafter) AddMaterialsFromArchive(
	ctx context.Context,
	attestationID, kind, namePrefix, archivePath string,
	format materials.ArchiveFormat,
	casBackend *casclient.CASBackend,
	runtimeAnnotations map[string]string,
	limits materials.ArchiveLimits,
	opts ...AddOpt,
) ([]*api.Attestation_Material, error) {
	if err := c.requireStateLoaded(); err != nil {
		return nil, fmt.Errorf("adding materials from archive: %w", err)
	}

	addOptions := &addOpts{}
	for _, opt := range opts {
		opt(addOptions)
	}

	// Validate kind up front so we fail fast before touching disk.
	kindVal, found := schemaapi.CraftingSchema_Material_MaterialType_value[kind]
	if !found {
		return nil, fmt.Errorf("%q kind not found. Available options are %q", kind, schemaapi.ListAvailableMaterialKind())
	}
	materialKind := schemaapi.CraftingSchema_Material_MaterialType(kindVal)

	// Seed the name allocator with existing material keys so we never collide.
	existingKeys := make([]string, 0, len(c.CraftingState.Attestation.GetMaterials()))
	for k := range c.CraftingState.Attestation.GetMaterials() {
		existingKeys = append(existingKeys, k)
	}
	allocator := materials.NewNameAllocator(existingKeys)

	// Create a temporary directory for per-entry files; cleaned up on return.
	tmpDir, err := os.MkdirTemp("", "chainloop-archive-*")
	if err != nil {
		return nil, fmt.Errorf("creating temp dir for archive expansion: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// Snapshot checkpoints for atomic rollback on any error path.
	var stagedNames []string
	var result []*api.Attestation_Material
	policyEvalCheckpoint := len(c.CraftingState.Attestation.PolicyEvaluations)

	rollback := func() {
		for _, n := range stagedNames {
			delete(c.CraftingState.Attestation.Materials, n)
		}
		c.CraftingState.Attestation.PolicyEvaluations = c.CraftingState.Attestation.PolicyEvaluations[:policyEvalCheckpoint]
	}

	// First pass: extract every entry to its own temp file. Material names are
	// assigned in a second pass over a sorted list so the file→name mapping is
	// deterministic and reproducible, independent of the order the archive
	// writer stored the entries. Each entry gets its own temp subdirectory so
	// two entries sharing a basename (e.g. "a/x.json" and "b/x.json") never
	// collide, while the temp file keeps the original basename so the recorded
	// material metadata preserves the real filename. Because names can only be
	// assigned once every entry is known, all extracted files coexist on disk
	// until the deferred cleanup — bounded by limits.MaxTotalSize.
	type archiveEntry struct {
		name    string // in-archive path, for error messages
		sortKey string // normalized path, precomputed once to order entries deterministically
		tmpPath string
	}
	var entries []archiveEntry

	walkErr := materials.WalkArchiveEntries(archivePath, format, limits, func(name string, r io.Reader) error {
		base := materials.ArchiveEntryBaseName(name)
		entryDir, err := os.MkdirTemp(tmpDir, "entry-*")
		if err != nil {
			return fmt.Errorf("creating temp dir for entry %q: %w", name, err)
		}
		tmpPath := filepath.Join(entryDir, base)
		tmp, err := os.Create(tmpPath)
		if err != nil {
			return fmt.Errorf("creating temp file for entry %q: %w", name, err)
		}

		if _, err := io.Copy(tmp, r); err != nil {
			tmp.Close()
			return fmt.Errorf("writing entry %q to temp file: %w", name, err)
		}
		// Check the Close error so a failed flush does not stage an incomplete file.
		if err := tmp.Close(); err != nil {
			return fmt.Errorf("closing temp file for entry %q: %w", name, err)
		}

		entries = append(entries, archiveEntry{name: name, sortKey: materials.NormalizeArchivePath(name), tmpPath: tmpPath})
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("expanding archive %q: %w", archivePath, walkErr)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("archive %q contains no processable entries", archivePath)
	}

	// Deterministic order: sort by the normalized entry path so the same archive
	// content always yields the same material names, and the first sorted entry
	// takes the exact --name (namePrefix).
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].sortKey < entries[j].sortKey
	})

	// Second pass: name (first entry = exact prefix, then "<prefix>-1", …) and stage.
	for _, e := range entries {
		matName := allocator.AllocateNamed(namePrefix)
		m := &schemaapi.CraftingSchema_Material{
			Optional: true,
			Type:     materialKind,
			Name:     matName,
		}

		mt, err := c.stageMaterial(ctx, m, e.tmpPath, casBackend, runtimeAnnotations, opts...)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("staging entry %q as material %q: %w", e.name, matName, err)
		}

		stagedNames = append(stagedNames, matName)
		result = append(result, mt)
	}

	// Optionally record the source archive once as an EVIDENCE material,
	// cross-linked with every exploded material in both directions via
	// chainloop.material.references. Staged inside this same transaction so the
	// whole set (exploded materials + archive + cross-links) commits or rolls
	// back atomically — a partial commit would otherwise leave orphaned
	// materials that a retry duplicates.
	if addOptions.recordSourceArchive {
		archiveBase := "material"
		if s := materials.SanitizeMaterialName(namePrefix); s != "" {
			archiveBase = s
		}
		archiveName := allocator.AllocateNamed(archiveBase + "-archive")

		explodedNames := make([]string, len(result))
		for i, mt := range result {
			explodedNames[i] = mt.GetId()
		}

		archiveMaterial := &schemaapi.CraftingSchema_Material{
			Optional: true,
			Type:     schemaapi.CraftingSchema_Material_EVIDENCE,
			Name:     archiveName,
		}
		if _, err := c.stageMaterial(ctx, archiveMaterial, archivePath,
			casBackend, map[string]string{materials.AnnotationMaterialReferences: strings.Join(explodedNames, ",")}, opts...); err != nil {
			rollback()
			return nil, fmt.Errorf("recording source archive %q as evidence %q: %w", archivePath, archiveName, err)
		}
		stagedNames = append(stagedNames, archiveName)

		// Reverse edge: point each exploded material back at the archive,
		// preserving any references a caller already set via runtimeAnnotations.
		for _, mt := range result {
			if mt.Annotations == nil {
				mt.Annotations = map[string]string{}
			}
			mt.Annotations[materials.AnnotationMaterialReferences] = materials.AppendReferences(mt.Annotations[materials.AnnotationMaterialReferences], archiveName)
		}
	}

	// Everything staged successfully; persist the whole set once.
	if err := c.stateManager.Write(ctx, attestationID, c.CraftingState); err != nil {
		// Roll back in-memory state including policy evaluations.
		rollback()
		return nil, fmt.Errorf("failed to persist crafting state: %w", err)
	}

	c.Logger.Debug().Int("count", len(result)).Str("archive", archivePath).Msg("added archive materials to state")
	return result, nil
}

// projectContext returns the project name and version from the workflow
// metadata so policy verifiers can pass them to the engine. Either may be
// empty (e.g. dry-run before workflow metadata is populated); built-ins
// must degrade gracefully in that case.
func (c *Crafter) projectContext() (string, string) {
	wf := c.CraftingState.GetAttestation().GetWorkflow()
	version := wf.GetVersion().GetVersion()
	if version == "" {
		// Fall back to the deprecated flat field for state written by older clients.
		//nolint:staticcheck // intentional fallback for backwards compatibility
		version = wf.GetProjectVersion()
	}
	return wf.GetProject(), version
}

// policyEvalMatches returns true if two policy evaluations refer to the same policy
// with the same arguments. It treats nil and empty maps as equivalent to handle
// protojson round-trip serialization where empty maps are omitted.
func policyEvalMatches(a, b *api.PolicyEvaluation) bool {
	return proto.Equal(a.GetPolicyReference(), b.GetPolicyReference()) && maps.Equal(a.GetWith(), b.GetWith())
}

// EvaluateAttestationPolicies evaluates the attestation-level policies and stores them in the attestation state.
// The phase parameter controls which policies are evaluated based on their attestation_phases spec field.
func (c *Crafter) EvaluateAttestationPolicies(ctx context.Context, attestationID string, statement *intoto.Statement, phase policies.EvalPhase) error {
	projectName, projectVersion := c.projectContext()

	// evaluate attestation-level policies
	pv := policies.NewPolicyVerifier(c.CraftingState.GetPolicies(), c.attClient, c.Logger,
		policies.WithAllowedHostnames(c.CraftingState.Attestation.PoliciesAllowedHostnames...),
		policies.WithDefaultGate(c.CraftingState.Attestation.GetBlockOnPolicyViolation()),
		policies.WithEvalPhase(phase),
		policies.WithProjectContext(projectName, projectVersion),
	)
	policyEvaluations, err := pv.VerifyStatement(ctx, statement)
	if err != nil {
		return fmt.Errorf("evaluating policies in statement: %w", err)
	}

	pgv := policies.NewPolicyGroupVerifier(c.CraftingState.GetPolicyGroups(), c.CraftingState.GetPolicies(), c.attClient, c.Logger,
		policies.WithAllowedHostnames(c.CraftingState.Attestation.PoliciesAllowedHostnames...),
		policies.WithDefaultGate(c.CraftingState.Attestation.GetBlockOnPolicyViolation()),
		policies.WithEvalPhase(phase),
		policies.WithProjectContext(projectName, projectVersion),
	)
	policyGroupResults, err := pgv.VerifyStatement(ctx, statement)
	if err != nil {
		return fmt.Errorf("evaluating policy groups in statement: %w", err)
	}

	// Eliminate duplicates by checking if they have been already evaluated
	// by comparing the policy reference and its arguments
	policyEvaluations = append(policyEvaluations, policyGroupResults...)
	var filteredPolicyEvaluations []*api.PolicyEvaluation
	for _, ev := range policyEvaluations {
		var duplicated bool
		for _, existing := range filteredPolicyEvaluations {
			if policyEvalMatches(existing, ev) {
				duplicated = true
				break
			}
		}

		if !duplicated {
			filteredPolicyEvaluations = append(filteredPolicyEvaluations, ev)
		}
	}

	policyEvaluations = filteredPolicyEvaluations

	// Preserve existing evaluations that were not re-evaluated in this phase:
	// - Material-level evaluations are always kept
	// - Attestation-level evaluations are kept if they weren't re-evaluated (e.g., from a different phase)
	for _, ev := range c.CraftingState.Attestation.PolicyEvaluations {
		if ev.MaterialName != "" {
			policyEvaluations = append(policyEvaluations, ev)
			continue
		}

		// Check if this attestation-level evaluation was re-evaluated in the current phase
		var reEvaluated bool
		for _, newEv := range policyEvaluations {
			if policyEvalMatches(newEv, ev) {
				reEvaluated = true
				break
			}
		}

		if !reEvaluated {
			policyEvaluations = append(policyEvaluations, ev)
		}
	}

	c.CraftingState.Attestation.PolicyEvaluations = policyEvaluations

	if err := c.stateManager.Write(ctx, attestationID, c.CraftingState); err != nil {
		return fmt.Errorf("failed to persist crafting state: %w", err)
	}

	return nil
}

func (c *Crafter) ValidateAttestation() error {
	if err := c.requireStateLoaded(); err != nil {
		return err
	}

	return c.CraftingState.ValidateComplete(c.CraftingState.GetDryRun())
}

func (c *Crafter) requireStateLoaded() error {
	if c.CraftingState == nil {
		return ErrAttestationStateNotLoaded
	}

	return nil
}

// verifyCommitWithPlatform attempts to verify commit signature using platform APIs
// Returns nil if verification is not available or not applicable
func verifyCommitWithPlatform(commit *HeadCommit, runner SupportedRunner, logger *zerolog.Logger) *api.Commit_CommitVerification {
	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Call runner's verification method directly
	verification := runner.VerifyCommitSignature(ctx, commit.Hash)
	if verification == nil {
		return nil
	}

	// The reason is not part of the attestation, so show it to explain the unavailable status
	if verification.Status == commitverification.VerificationStatusUnavailable && logger != nil {
		logger.Warn().Str("platform", verification.Platform).Str("reason", verification.Reason).Msg("commit signature verification unavailable")
	}

	// Convert from commitverification type to protobuf type
	return convertCommitVerification(verification)
}

// convertCommitVerification converts from commitverification.CommitVerification to protobuf type
func convertCommitVerification(v *commitverification.CommitVerification) *api.Commit_CommitVerification {
	if v == nil {
		return nil
	}

	// Convert status enum
	var status api.Commit_CommitVerification_VerificationStatus
	switch v.Status {
	case commitverification.VerificationStatusVerified:
		status = api.Commit_CommitVerification_verified
	case commitverification.VerificationStatusUnverified:
		status = api.Commit_CommitVerification_unverified
	case commitverification.VerificationStatusUnavailable:
		status = api.Commit_CommitVerification_unavailable
	case commitverification.VerificationStatusNotApplicable:
		status = api.Commit_CommitVerification_not_applicable
	default:
		status = api.Commit_CommitVerification_unspecified
	}

	return &api.Commit_CommitVerification{
		Attempted:          v.Attempted,
		Status:             status,
		Reason:             v.Reason,
		Platform:           v.Platform,
		KeyId:              v.KeyID,
		SignatureAlgorithm: v.SignatureAlgorithm,
	}
}
