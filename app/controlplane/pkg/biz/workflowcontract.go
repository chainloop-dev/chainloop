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

package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"buf.build/go/protoyaml"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/auditor/events"
	"github.com/chainloop-dev/chainloop/pkg/otelx"

	schemav1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/policies"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/unmarshal"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	loader "github.com/chainloop-dev/chainloop/pkg/policies"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
)

var workflowContractTracer = otelx.Tracer("chainloop-controlplane", "biz/workflowcontract")

type WorkflowContract struct {
	ID   uuid.UUID
	Name string
	// Deprecated: use description from the version instead
	Description             string
	LatestRevision          int
	LatestRevisionCreatedAt *time.Time
	CreatedAt               *time.Time
	UpdatedAt               *time.Time
	// WorkflowRefs is the list of workflows associated with this contract
	WorkflowRefs []*WorkflowRef
	// entity the contract is scoped to, if not set it's scoped to the organization
	ScopedEntity *ScopedEntity
}

type ScopedEntity struct {
	// Type is the type of the scoped entity i.e project or org
	Type string
	// ID is the id of the scoped entity
	ID uuid.UUID
	// Name is the name of the scoped entity
	Name string
}

type WorkflowContractVersion struct {
	ID          uuid.UUID
	Description string
	Revision    int
	CreatedAt   *time.Time
	Schema      *Contract
}

type Contract struct {
	// Raw representation of the contract in yaml, json, or cue
	// it maintain the format provided by the user
	Raw []byte
	// Detected format as provided by the user
	Format unmarshal.RawFormat
	// marshalled proto v1 contract
	// Deprecated: use Schemav2 instead
	Schema *schemav1.CraftingSchema
	// marshalled proto v2 contract
	Schemav2 *schemav1.CraftingSchemaV2
}

// isV2Schema returns true if the contract uses the v2 CraftingSchema format
func (c *Contract) isV2Schema() bool {
	return c.Schemav2 != nil
}

// isV1Schema returns true if the contract uses the v1 CraftingSchema format
func (c *Contract) isV1Schema() bool {
	return c.Schema != nil
}

type WorkflowContractWithVersion struct {
	Contract *WorkflowContract
	Version  *WorkflowContractVersion
	Changed  bool
	// ScopeChange is the change of level that the update made, nil when it did not change it
	ScopeChange *ContractScopeTransition
}

// ContractScopeTransition is a change of the level of a contract. The repository reads both
// levels under the contract lock. A nil scoped entity is the organization level.
type ContractScopeTransition struct {
	From, To *ScopedEntity
}

type WorkflowContractRepo interface {
	Create(ctx context.Context, opts *ContractCreateOpts) (*WorkflowContract, error)
	List(ctx context.Context, orgID uuid.UUID, filter *WorkflowContractListFilters) ([]*WorkflowContract, error)
	FindByIDInOrg(ctx context.Context, orgID, ID uuid.UUID) (*WorkflowContract, error)
	FindByNameInOrg(ctx context.Context, orgID uuid.UUID, name string, opts ...ContractQueryOpt) (*WorkflowContract, error)
	Describe(ctx context.Context, orgID, contractID uuid.UUID, revision int, opts ...ContractQueryOpt) (*WorkflowContractWithVersion, error)
	FindVersionByID(ctx context.Context, versionID uuid.UUID) (*WorkflowContractWithVersion, error)
	Update(ctx context.Context, orgID uuid.UUID, name string, opts *ContractUpdateOpts, queryOpts ...ContractQueryOpt) (*WorkflowContractWithVersion, error)
	SoftDelete(ctx context.Context, contractID uuid.UUID) error
}

type ContractQueryOpts struct {
	// SkipGetReferences will skip the get references subquery
	// The references are composed by the project name and workflow name
	SkipGetReferences bool
	// ReferencesInProjects confines the references to the workflows of these projects. nil means
	// no filter is applied; a non-nil empty list matches no project, so no reference is returned.
	ReferencesInProjects []uuid.UUID
}

type ContractQueryOpt func(opts *ContractQueryOpts)

func WithoutReferences() ContractQueryOpt {
	return func(opts *ContractQueryOpts) {
		opts.SkipGetReferences = true
	}
}

// WithReferencesInProjects confines the workflow references of the contract to the given projects,
// so that a caller only learns about the workflows of the projects it can see (GHSA-hjc7-j8v3-8gh2).
// nil means no filter is applied.
func WithReferencesInProjects(projectIDs []uuid.UUID) ContractQueryOpt {
	return func(opts *ContractQueryOpts) {
		opts.ReferencesInProjects = projectIDs
	}
}

// NewContractQueryOpts applies the given options.
func NewContractQueryOpts(opts ...ContractQueryOpt) *ContractQueryOpts {
	c := &ContractQueryOpts{}
	for _, opt := range opts {
		opt(c)
	}

	return c
}

type ContractCreateOpts struct {
	Name        string
	OrgID       uuid.UUID
	Description *string
	// raw representation of the contract in whatever original format it was (json, yaml, ...)
	Contract *Contract
	// ProjectID indicates the project to be scoped to
	ProjectID *uuid.UUID
}

type ContractUpdateOpts struct {
	Description *string
	// raw representation of the contract in whatever original format it was (json, yaml, ...)
	Contract *Contract
	// Scope converts the contract to the organization level or to a project level
	Scope *ContractScopeChange
}

type WorkflowContractUseCase struct {
	repo           WorkflowContractRepo
	logger         *log.Helper
	policyRegistry *policies.Registry
	auditorUC      *AuditorUseCase
}

func NewWorkflowContractUseCase(repo WorkflowContractRepo, policyRegistry *policies.Registry, auditorUC *AuditorUseCase, logger log.Logger) *WorkflowContractUseCase {
	return &WorkflowContractUseCase{repo: repo, policyRegistry: policyRegistry, auditorUC: auditorUC, logger: log.NewHelper(logger)}
}

type WorkflowContractListFilters struct {
	// FilterByProjects narrows the result to the given projects. nil means no filter is applied;
	// a non-nil empty list matches no project, so only the organization's global contracts.
	// It confines the workflow references of the returned contracts to the same projects.
	FilterByProjects []uuid.UUID
}

type WorkflowListOpt func(opts *WorkflowContractListFilters)

func WithProjectFilter(projectIDs []uuid.UUID) WorkflowListOpt {
	return func(opts *WorkflowContractListFilters) {
		opts.FilterByProjects = projectIDs
	}
}

func (uc *WorkflowContractUseCase) List(ctx context.Context, orgID string, opts ...WorkflowListOpt) ([]*WorkflowContract, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.List")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	filters := &WorkflowContractListFilters{}
	for _, opt := range opts {
		opt(filters)
	}

	return uc.repo.List(ctx, orgUUID, filters)
}

func (uc *WorkflowContractUseCase) FindByIDInOrg(ctx context.Context, orgID, contractID string) (*WorkflowContract, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.FindByIDInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	contractUUID, err := uuid.Parse(contractID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.repo.FindByIDInOrg(ctx, orgUUID, contractUUID)
}

func (uc *WorkflowContractUseCase) FindByNameInOrg(ctx context.Context, orgID, name string, opts ...ContractQueryOpt) (*WorkflowContract, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.FindByNameInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.repo.FindByNameInOrg(ctx, orgUUID, name, opts...)
}

func (c *WorkflowContract) IsGlobalScoped() bool {
	return c.ScopedEntity == nil
}

func (c *WorkflowContract) IsProjectScoped() bool {
	return c.ScopedEntity != nil && c.ScopedEntity.Type == string(ContractScopeProject)
}

type WorkflowContractCreateOpts struct {
	OrgID, Name string
	RawSchema   []byte
	Description *string
	ProjectID   *uuid.UUID
	// Make sure that the name is unique in the organization
	AddUniquePrefix bool
}

// createDefaultContract creates a new default contract with the specified name
func createDefaultContract(name string) (*Contract, error) {
	defaultSchema := &schemav1.CraftingSchemaV2{
		ApiVersion: "chainloop.dev/v1",
		Kind:       "Contract",
		Metadata:   &schemav1.Metadata{Name: name},
		Spec:       &schemav1.CraftingSchemaV2Spec{},
	}

	// Marshal to YAML using protoyaml
	rawYAML, err := protoyaml.Marshal(defaultSchema)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal default contract to YAML: %w", err)
	}

	// Convert to v1 for backward compatibility with old CLIs
	v1Schema := defaultSchema.ToV1()
	return &Contract{
		Raw:      rawYAML,
		Format:   unmarshal.RawFormatYAML,
		Schema:   v1Schema,
		Schemav2: defaultSchema,
	}, nil
}

func (uc *WorkflowContractUseCase) Create(ctx context.Context, opts *WorkflowContractCreateOpts) (*WorkflowContract, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.Create")
	defer span.End()

	if opts.OrgID == "" {
		return nil, NewErrValidationStr("organization is required")
	}

	orgUUID, err := uuid.Parse(opts.OrgID)
	if err != nil {
		return nil, err
	}

	if opts.Name == "" {
		return nil, NewErrValidationStr("name is required")
	}

	if err := ValidateIsDNS1123(opts.Name); err != nil {
		return nil, NewErrValidation(err)
	}

	var contract *Contract
	if len(opts.RawSchema) > 0 {
		// Load the provided contract
		c, err := identifyUnMarshalAndValidateRawContract(opts.RawSchema)
		if err != nil {
			return nil, fmt.Errorf("failed to load contract: %w", err)
		}
		contract = c
	} else {
		// Use default contract with the user-provided name
		c, err := createDefaultContract(opts.Name)
		if err != nil {
			return nil, fmt.Errorf("failed to create default contract: %w", err)
		}
		contract = c
	}

	// Create a workflow with a unique name if needed
	args := &ContractCreateOpts{
		OrgID:       orgUUID,
		Name:        opts.Name,
		Description: opts.Description,
		Contract:    contract,
		ProjectID:   opts.ProjectID,
	}

	var c *WorkflowContract
	if opts.AddUniquePrefix {
		c, err = uc.createWithUniqueName(ctx, args)
	} else {
		c, err = uc.repo.Create(ctx, args)
	}

	if err != nil {
		if IsErrAlreadyExists(err) {
			return nil, NewErrAlreadyExistsStr("name already taken")
		}

		return nil, fmt.Errorf("failed to create contract: %w", err)
	}

	// Dispatch the event
	uc.auditorUC.Dispatch(ctx, &events.WorkflowContractCreated{
		WorkflowContractBase: &events.WorkflowContractBase{
			WorkflowContractID:   &c.ID,
			WorkflowContractName: c.Name,
		},
	}, &orgUUID)

	return c, nil
}

func (uc *WorkflowContractUseCase) createWithUniqueName(ctx context.Context, opts *ContractCreateOpts) (*WorkflowContract, error) {
	originalName := opts.Name

	for i := 0; i < RandomNameMaxTries; i++ {
		// append a suffiEmptyDefaultContractx
		if i > 0 {
			var err error
			opts.Name, err = generateValidDNS1123WithSuffix(originalName)
			if err != nil {
				return nil, fmt.Errorf("failed to generate random name: %w", err)
			}
		}

		c, err := uc.repo.Create(ctx, opts)
		if err != nil {
			if IsErrAlreadyExists(err) {
				continue
			}

			return nil, fmt.Errorf("failed to create contract: %w", err)
		}

		return c, nil
	}

	return nil, NewErrValidationStr("name already taken")
}

func (uc *WorkflowContractUseCase) Describe(ctx context.Context, orgID, contractID string, revision int, opts ...ContractQueryOpt) (*WorkflowContractWithVersion, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.Describe")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, err
	}

	contractUUID, err := uuid.Parse(contractID)
	if err != nil {
		return nil, err
	}

	desc, err := uc.repo.Describe(ctx, orgUUID, contractUUID, revision, opts...)
	if err != nil {
		return nil, err
	}

	// If the requested revision has a description, make it the default
	if desc.Version.Description != "" {
		desc.Contract.Description = desc.Version.Description
	}

	return desc, nil
}

func (uc *WorkflowContractUseCase) FindVersionByID(ctx context.Context, versionID string) (*WorkflowContractWithVersion, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.FindVersionByID")
	defer span.End()

	versionUUID, err := uuid.Parse(versionID)
	if err != nil {
		return nil, err
	}

	r, err := uc.repo.FindVersionByID(ctx, versionUUID)
	if err != nil {
		return nil, fmt.Errorf("finding contract version: %w", err)
	} else if r == nil {
		return nil, NewErrNotFound("contract version")
	}

	return r, nil
}

type WorkflowContractUpdateOpts struct {
	RawSchema   []byte
	Description *string
	// Scope converts the contract to the organization level or to a project level.
	// When nil, the level of the contract does not change.
	Scope *ContractScopeChange
}

// ContractScopeChange is the level that a contract converts to.
type ContractScopeChange struct {
	// ProjectID is the project that the contract converts to.
	// When nil, the contract converts to the organization level.
	ProjectID *uuid.UUID
}

// Update updates the contract. queryOpts shape the contract that it returns.
func (uc *WorkflowContractUseCase) Update(ctx context.Context, orgID, name string, opts *WorkflowContractUpdateOpts, queryOpts ...ContractQueryOpt) (*WorkflowContractWithVersion, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.Update")
	defer span.End()

	if opts == nil {
		return nil, NewErrValidationStr("no updates provided")
	}

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, err
	}

	var contract *Contract
	if len(opts.RawSchema) > 0 {
		c, err := identifyUnMarshalAndValidateRawContract(opts.RawSchema)
		if err != nil {
			return nil, fmt.Errorf("failed to load contract: %w", err)
		}

		contract = c
	}

	wfContractPreUpdate, err := uc.repo.FindByNameInOrg(ctx, orgUUID, name)
	if err != nil {
		return nil, fmt.Errorf("failed to find contract %s in org %s: %w", name, orgUUID, err)
	}

	args := &ContractUpdateOpts{Description: opts.Description, Contract: contract, Scope: opts.Scope}
	c, err := uc.repo.Update(ctx, orgUUID, name, args, queryOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to update contract: %w", err)
	} else if c == nil {
		return nil, NewErrNotFound("contract")
	}

	// Dispatch the event
	eventPayload := &events.WorkflowContractUpdated{
		WorkflowContractBase: &events.WorkflowContractBase{
			WorkflowContractID:   &c.Contract.ID,
			WorkflowContractName: c.Contract.Name,
		},
		NewDescription: opts.Description,
	}

	// Check if the revisions have changed
	changed := wfContractPreUpdate.LatestRevision != c.Version.Revision
	if changed {
		eventPayload.NewRevision = &c.Version.Revision
		eventPayload.NewRevisionID = &c.Version.ID
	}

	uc.auditorUC.Dispatch(ctx, eventPayload, &orgUUID)

	// A conversion between the organization level and a project level gets its own event.
	// Both levels come from the repository, which read them under the contract lock.
	if c.ScopeChange != nil {
		uc.auditorUC.Dispatch(ctx, &events.WorkflowContractScopeChanged{
			WorkflowContractBase: eventPayload.WorkflowContractBase,
			OldScope:             contractScopeForEvent(c.ScopeChange.From),
			NewScope:             contractScopeForEvent(c.ScopeChange.To),
		}, &orgUUID)
	}

	c.Changed = changed

	return c, nil
}

// contractScopeForEvent returns a level of a contract, as the audit events show it.
// A nil scoped entity is the organization level.
func contractScopeForEvent(s *ScopedEntity) *events.WorkflowContractScope {
	if s == nil || s.Type != string(ContractScopeProject) {
		return &events.WorkflowContractScope{Type: events.WorkflowContractScopeOrganization}
	}

	return &events.WorkflowContractScope{
		Type:        events.WorkflowContractScopeProject,
		ProjectID:   &s.ID,
		ProjectName: s.Name,
	}
}

// RevisionWouldChange reports whether applying rawSchema to the contract
// identified by contractID would create a new revision, without persisting
// anything. It mirrors the change detection performed by the data layer on
// Update (a new revision is created only when the stored raw body differs from
// the incoming one), so dry-run apply and real apply agree on the outcome.
func (uc *WorkflowContractUseCase) RevisionWouldChange(ctx context.Context, orgID, contractID string, rawSchema []byte) (bool, error) {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.RevisionWouldChange")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return false, err
	}

	contractUUID, err := uuid.Parse(contractID)
	if err != nil {
		return false, err
	}

	incoming, err := identifyUnMarshalAndValidateRawContract(rawSchema)
	if err != nil {
		return false, fmt.Errorf("failed to load contract: %w", err)
	}

	// revision 0 means the latest version
	latest, err := uc.repo.Describe(ctx, orgUUID, contractUUID, 0)
	if err != nil {
		return false, err
	}

	// Same rule used by the data layer on Update: a new revision is created
	// only when the stored raw body differs from the incoming one. The CLI sends
	// verbatim contract bytes on every apply path, so dry-run apply and real
	// apply see identical bytes for the same file.
	return !bytes.Equal(latest.Version.Schema.Raw, incoming.Raw), nil
}

// ValidateContractPolicies checks that policies and policy groups referenced by the contract
// exist. batchPolicyNames and batchPolicyGroupNames carry the names of resources being
// created/updated in the same batch apply: references to those are treated as known instead of
// being resolved against the registry, since they may not be persisted yet (e.g. during
// dry-run). Remote references are still validated regardless. batchPolicies optionally carries the
// specs of those policies by name, so their inputs and material applicability are validated too.
func (uc *WorkflowContractUseCase) ValidateContractPolicies(ctx context.Context, rawSchema []byte, token string, batchPolicyNames, batchPolicyGroupNames []string, batchPolicies map[string]*schemav1.Policy) error {
	// Validate that externally provided policies exist
	c, err := identifyUnMarshalAndValidateRawContract(rawSchema)
	if err != nil {
		return NewErrValidation(err)
	}

	switch {
	case c.isV1Schema():
		// Handle v1 schema
		// DEPRECATED: v1 schema is deprecated, use v2 Contract format instead
		schema := c.Schema
		for _, att := range schema.GetPolicies().GetAttestation() {
			if _, err := uc.findAndValidatePolicy(ctx, att, token, batchPolicyNames, batchPolicies); err != nil {
				return NewErrValidation(err)
			}
		}
		for _, att := range schema.GetPolicies().GetMaterials() {
			if err := uc.findAndValidateMaterialPolicy(ctx, att, token, batchPolicyNames, batchPolicies, schema.GetMaterials()); err != nil {
				return NewErrValidation(err)
			}
		}
		for _, gatt := range schema.GetPolicyGroups() {
			if _, err := uc.findAndValidatePolicyGroup(ctx, gatt, token, batchPolicyGroupNames); err != nil {
				return NewErrValidation(err)
			}
		}
	case c.isV2Schema():
		// Handle v2 schema
		spec := c.Schemav2.GetSpec()
		if spec.GetPolicies() != nil {
			for _, att := range spec.GetPolicies().GetAttestation() {
				if _, err := uc.findAndValidatePolicy(ctx, att, token, batchPolicyNames, batchPolicies); err != nil {
					return NewErrValidation(err)
				}
			}
			for _, att := range spec.GetPolicies().GetMaterials() {
				if err := uc.findAndValidateMaterialPolicy(ctx, att, token, batchPolicyNames, batchPolicies, spec.GetMaterials()); err != nil {
					return NewErrValidation(err)
				}
			}
		}
		for _, gatt := range spec.GetPolicyGroups() {
			if _, err := uc.findAndValidatePolicyGroup(ctx, gatt, token, batchPolicyGroupNames); err != nil {
				return NewErrValidation(err)
			}
		}
	default:
		return NewErrValidation(fmt.Errorf("invalid schema format"))
	}

	return nil
}

func (uc *WorkflowContractUseCase) ValidatePolicyAttachment(ctx context.Context, providerName string, att *schemav1.PolicyAttachment, token string) error {
	provider, err := uc.findProvider(providerName)
	if err != nil {
		return err
	}

	if err = provider.ValidateAttachment(ctx, att, providerAuthOpts(ctx, token, "")); err != nil {
		if errors.Is(err, policies.ErrUnauthorized) {
			return NewErrUnauthorized(fmt.Errorf("invalid attachment: %w", err))
		}
		return fmt.Errorf("invalid attachment: %w", err)
	}

	return nil
}

func (uc *WorkflowContractUseCase) findAndValidatePolicy(ctx context.Context, att *schemav1.PolicyAttachment, token string, batchPolicyNames []string, batchPolicies map[string]*schemav1.Policy) (*schemav1.Policy, error) {
	var policy *schemav1.Policy

	if att.GetEmbedded() != nil {
		policy = att.GetEmbedded()
	}

	// if it should come from a provider, check that it's available
	// [chainloop://][provider:][org_name/]name
	if loader.IsProviderScheme(att.GetRef()) {
		pr := loader.ProviderParts(att.GetRef())
		// Policies created/updated in the same batch apply may not be persisted yet, so
		// treat references to them as known instead of resolving against the registry. Only
		// bare references (no provider/org) can name a batch-local policy; references that
		// explicitly target a remote provider or org are always validated.
		if pr.Provider == "" && pr.OrgName == "" && (slices.Contains(batchPolicyNames, pr.Name) || batchPolicies[pr.Name] != nil) {
			// Use the batch spec when the caller sent it, so the same checks as a real apply
			// run. Without it the policy is only known and nothing else can be validated.
			policy = batchPolicies[pr.Name]
		} else {
			// Validate attachment
			if err := uc.ValidatePolicyAttachment(ctx, pr.Provider, att, token); err != nil {
				return nil, err
			}

			// The control plane is a non-CLI caller, so resolve the true latest revision
			// and skip CLI-version compatibility gating.
			remotePolicy, err := uc.GetPolicy(ctx, pr.Provider, pr.Name, pr.OrgName, "", token, policies.WithIgnoreCLICompatibility())
			if err != nil {
				return nil, err
			}
			policy = remotePolicy.Policy
		}
	}

	if policy != nil {
		// validate policy arguments
		with := att.GetWith()
		for _, input := range policy.GetSpec().GetInputs() {
			_, ok := with[input.GetName()]
			if !ok && input.GetRequired() {
				return nil, NewErrValidation(fmt.Errorf("missing required input %q", input.GetName()))
			}
		}
	}

	// return policy or nil, as it might not be available in this context
	return policy, nil
}

// findAndValidateMaterialPolicy validates a material policy attachment and, when its
// policy can be resolved, checks that the attachment can apply to at least one material.
func (uc *WorkflowContractUseCase) findAndValidateMaterialPolicy(ctx context.Context, att *schemav1.PolicyAttachment, token string, batchPolicyNames []string, batchPolicies map[string]*schemav1.Policy, materials []*schemav1.CraftingSchema_Material) error {
	policy, err := uc.findAndValidatePolicy(ctx, att, token, batchPolicyNames, batchPolicies)
	if err != nil {
		return err
	}

	// the policy might not be available in this context (local or batch-local policy)
	if policy == nil {
		return nil
	}

	return loader.ValidateMaterialAttachment(policy, att, materials)
}

func (uc *WorkflowContractUseCase) findAndValidatePolicyGroup(ctx context.Context, att *schemav1.PolicyGroupAttachment, token string, batchPolicyGroupNames []string) (*schemav1.PolicyGroup, error) {
	if !loader.IsProviderScheme(att.GetRef()) {
		// Otherwise, don't return an error, as it might consist of a local policy, not available in this context
		return nil, nil
	}

	// if it should come from a provider, check that it's available
	// [chainloop://][provider/]name
	pr := loader.ProviderParts(att.GetRef())
	// Policy groups created/updated in the same batch apply may not be persisted yet, so
	// treat references to them as known instead of resolving against the registry. Only bare
	// references (no provider/org) can name a batch-local group; references that explicitly
	// target a remote provider or org are always validated.
	if pr.Provider == "" && pr.OrgName == "" && slices.Contains(batchPolicyGroupNames, pr.Name) {
		return nil, nil
	}
	// The control plane is a non-CLI caller, so resolve the true latest revision
	// and skip CLI-version compatibility gating.
	remoteGroup, err := uc.GetPolicyGroup(ctx, pr.Provider, pr.Name, pr.OrgName, "", token, policies.WithIgnoreCLICompatibility())
	if err != nil {
		return nil, NewErrValidation(fmt.Errorf("failed to get policy group: %w", err))
	}

	if remoteGroup.PolicyGroup != nil {
		// validate group arguments
		with := att.GetWith()
		for _, input := range remoteGroup.PolicyGroup.GetSpec().GetInputs() {
			_, ok := with[input.GetName()]
			if !ok && input.GetRequired() {
				return nil, NewErrValidation(fmt.Errorf("missing required input %q for group", input.GetName()))
			}

			if input.GetRequired() && input.GetDefault() != "" {
				return nil, NewErrValidation(fmt.Errorf("input %s can not be required and have a default at the same time", input.GetName()))
			}
		}
	}

	// Validate skip list
	if err := uc.validateSkipList(ctx, remoteGroup.PolicyGroup, att, token); err != nil {
		return nil, fmt.Errorf("failed to validate skip list: %w", err)
	}

	return remoteGroup.PolicyGroup, nil
}

// validateSkipList checks if policy names in the skip list exist in the group
// and returns an error if any unknown policy names are found
func (uc *WorkflowContractUseCase) validateSkipList(ctx context.Context, group *schemav1.PolicyGroup, groupAtt *schemav1.PolicyGroupAttachment, token string) error {
	if len(groupAtt.GetSkip()) == 0 {
		return nil
	}

	// Collect all policy names in the group
	policyNames := make(map[string]bool)
	policies := group.GetSpec().GetPolicies()

	// Collect material policy names
	for _, groupMaterial := range policies.GetMaterials() {
		for _, policyAtt := range groupMaterial.GetPolicies() {
			// Group member policies come from an already-resolved remote group, never batch-local.
			policy, err := uc.findAndValidatePolicy(ctx, policyAtt, token, nil, nil)
			if err != nil {
				return fmt.Errorf("failed to get policy name during skip list validation: %w", err)
			}
			policyNames[policy.GetMetadata().GetName()] = true
		}
	}

	// Collect attestation policy names
	for _, policyAtt := range policies.GetAttestation() {
		policy, err := uc.findAndValidatePolicy(ctx, policyAtt, token, nil, nil)
		if err != nil {
			return fmt.Errorf("failed to get policy name during skip list validation: %w", err)
		}
		policyNames[policy.GetMetadata().GetName()] = true
	}

	// Check each skip entry against collected policy names and collect unknown ones
	var unknownPolicies []string
	for _, skipName := range groupAtt.GetSkip() {
		if !policyNames[skipName] {
			unknownPolicies = append(unknownPolicies, skipName)
		}
	}

	// Return error if there are unknown policies
	if len(unknownPolicies) > 0 {
		return fmt.Errorf("policy %q not found in policy group %q", strings.Join(unknownPolicies, ", "), group.GetMetadata().GetName())
	}

	return nil
}

// Delete soft-deletes the entry
func (uc *WorkflowContractUseCase) Delete(ctx context.Context, orgID, contractID string) error {
	ctx, span := otelx.Start(ctx, workflowContractTracer, "WorkflowContractUseCase.Delete")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return err
	}

	contractUUID, err := uuid.Parse(contractID)
	if err != nil {
		return err
	}

	// Make sure that the contract is from this org and it has not associated workflows
	contract, err := uc.repo.FindByIDInOrg(ctx, orgUUID, contractUUID)
	if err != nil {
		return err
	}

	if contract == nil {
		return NewErrNotFound("contract")
	}

	if len(contract.WorkflowRefs) > 0 {
		return NewErrValidation(errors.New("there are associated workflows with this contract, delete them first"))
	}

	// Check that the workflow to delete belongs to the provided organization
	if err := uc.repo.SoftDelete(ctx, contractUUID); err != nil {
		return fmt.Errorf("failed to delete contract: %w", err)
	}

	// Dispatch the event
	uc.auditorUC.Dispatch(ctx, &events.WorkflowContractDeleted{
		WorkflowContractBase: &events.WorkflowContractBase{
			WorkflowContractID:   &contract.ID,
			WorkflowContractName: contract.Name,
		},
	}, &orgUUID)

	return nil
}

type RemotePolicy struct {
	ProviderRef *policies.PolicyReference
	Policy      *schemav1.Policy
}

type RemotePolicyGroup struct {
	ProviderRef *policies.PolicyReference
	PolicyGroup *schemav1.PolicyGroup
}

// providerAuthOpts forwards the originating CLI's version (read from the
// inbound gRPC metadata) to the policy provider so the provider can correlate
// requests with the CLI release that triggered them.
func providerAuthOpts(ctx context.Context, token, currentOrgName string) policies.ProviderAuthOpts {
	return policies.ProviderAuthOpts{
		Token:      token,
		OrgName:    currentOrgName,
		CLIVersion: entities.GetCLIVersionFromHeader(ctx),
	}
}

// GetPolicy retrieves a policy from a policy provider.
// See policies.WithIgnoreCLICompatibility for the available resolution options.
func (uc *WorkflowContractUseCase) GetPolicy(ctx context.Context, providerName, policyName, policyOrgName, currentOrgName, token string, opts ...policies.ResolveOption) (*RemotePolicy, error) {
	provider, err := uc.findProvider(providerName)
	if err != nil {
		return nil, err
	}

	policy, ref, err := provider.Resolve(ctx, policyName, policyOrgName, providerAuthOpts(ctx, token, currentOrgName), opts...)
	if err != nil {
		if errors.Is(err, policies.ErrNotFound) {
			return nil, NewErrNotFound(fmt.Sprintf("policy %q", policyName))
		}
		if errors.Is(err, policies.ErrUnauthorized) {
			return nil, NewErrUnauthorized(fmt.Errorf("failed to resolve policy %q: %w", policyName, err))
		}

		return nil, fmt.Errorf("failed to resolve policy: %w. Available providers: %s", err, uc.policyRegistry.GetProviderNames())
	}

	return &RemotePolicy{Policy: policy, ProviderRef: ref}, nil
}

// GetPolicyGroup retrieves a policy group from a policy provider.
// See policies.WithIgnoreCLICompatibility for the available resolution options.
func (uc *WorkflowContractUseCase) GetPolicyGroup(ctx context.Context, providerName, groupName, groupOrgName, currentOrgName, token string, opts ...policies.ResolveOption) (*RemotePolicyGroup, error) {
	provider, err := uc.findProvider(providerName)
	if err != nil {
		return nil, err
	}

	group, ref, err := provider.ResolveGroup(ctx, groupName, groupOrgName, providerAuthOpts(ctx, token, currentOrgName), opts...)
	if err != nil {
		if errors.Is(err, policies.ErrNotFound) {
			return nil, NewErrNotFound(fmt.Sprintf("policy group %q", groupName))
		}
		if errors.Is(err, policies.ErrUnauthorized) {
			return nil, NewErrUnauthorized(fmt.Errorf("failed to resolve policy group %q: %w", groupName, err))
		}

		return nil, fmt.Errorf("failed to resolve policy: %w. Available providers: %s", err, uc.policyRegistry.GetProviderNames())
	}

	return &RemotePolicyGroup{PolicyGroup: group, ProviderRef: ref}, nil
}

func (uc *WorkflowContractUseCase) findProvider(providerName string) (*policies.PolicyProvider, error) {
	if len(uc.policyRegistry.GetProviderNames()) == 0 {
		return nil, fmt.Errorf("policy providers not configured. Make sure your policy group is referenced with file:// or https:// protocol")
	}

	var provider = uc.policyRegistry.DefaultProvider()
	if providerName != "" {
		provider = uc.policyRegistry.GetProvider(providerName)
	}

	if provider == nil {
		return nil, fmt.Errorf("failed to resolve provider: %s. Available providers: %s", providerName, uc.policyRegistry.GetProviderNames())
	}

	return provider, nil
}

// UnmarshalAndValidateRawContract Takes the raw contract + format and will unmarshal the contract and validate it
func UnmarshalAndValidateRawContract(raw []byte, format unmarshal.RawFormat) (*Contract, error) {
	// Try parsing as v2 Contract format first
	v2Contract := &schemav1.CraftingSchemaV2{}
	v2Err := unmarshal.FromRaw(raw, format, v2Contract, true)
	if v2Err == nil {
		// Custom Validations
		if err := v2Contract.ValidateUniqueMaterialName(); err != nil {
			return nil, NewErrValidation(fmt.Errorf("unique material name validation failed: %w", err))
		}
		if err := v2Contract.ValidatePolicyAttachments(); err != nil {
			return nil, NewErrValidation(fmt.Errorf("policy attachment validation failed: %w", err))
		}
		// Convert to v1 for backward compatibility with old CLIs
		v1Schema := v2Contract.ToV1()
		return &Contract{Raw: raw, Format: format, Schema: v1Schema, Schemav2: v2Contract}, nil
	}

	// Fallback to v1 CraftingSchema format
	// DEPRECATED: v1 schema is deprecated, use v2 Contract format instead
	v1Contract := &schemav1.CraftingSchema{}
	v1Err := unmarshal.FromRaw(raw, format, v1Contract, true)
	if v1Err == nil {
		// Custom Validations
		if err := v1Contract.ValidateUniqueMaterialName(); err != nil {
			return nil, NewErrValidation(fmt.Errorf("unique material name validation failed: %w", err))
		}
		if err := v1Contract.ValidatePolicyAttachments(); err != nil {
			return nil, NewErrValidation(fmt.Errorf("policy attachment validation failed: %w", err))
		}
		return &Contract{Raw: raw, Format: format, Schema: v1Contract}, nil
	}

	// Both parsing attempts failed
	// Best effort: provide errors for both schemas
	return nil, NewErrValidation(fmt.Errorf("contract validation failed:\n  v2 Contract format error: %w\n  v1 CraftingSchema format error: %w", v2Err, v1Err))
}

// Will try to figure out the format of the raw contract and validate it
func identifyUnMarshalAndValidateRawContract(raw []byte) (*Contract, error) {
	format, err := unmarshal.IdentifyFormat(raw)
	if err != nil {
		return nil, fmt.Errorf("identify contract: %w", err)
	}

	return UnmarshalAndValidateRawContract(raw, format)
}

// SchemaToRawContract generates a default representation of a contract
func SchemaToRawContract(contract *schemav1.CraftingSchema) (*Contract, error) {
	marshaler := protojson.MarshalOptions{Indent: "  "}
	r, err := marshaler.Marshal(contract)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal contract: %w", err)
	}

	return &Contract{Raw: r, Format: unmarshal.RawFormatJSON, Schema: contract}, nil
}

// ContractScope represents a polymorphic relationship between a contract and a project or organization
type ContractScope string

const (
	ContractScopeProject ContractScope = "project"
	ContractScopeOrg     ContractScope = "org"
)

// Values implement https://pkg.go.dev/entgo.io/ent/schema/field#EnumValues
func (ContractScope) Values() (values []string) {
	values = append(values,
		string(ContractScopeProject),
		string(ContractScopeOrg),
	)

	return
}
