//
// Copyright 2023-2026 The Chainloop Authors.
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
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	"github.com/chainloop-dev/chainloop/pkg/netguard"
	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/chainloop-dev/chainloop/pkg/servicelogger"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"
)

var integrationTracer = otelx.Tracer("chainloop-controlplane", "biz/integration")

type IntegrationAttachment struct {
	ID                        uuid.UUID
	CreatedAt                 *time.Time
	Config                    []byte
	WorkflowID, IntegrationID uuid.UUID
}

type Integration struct {
	ID uuid.UUID
	// Kind is the type of the integration, it matches the registered plugin ID
	Kind string
	// Name is a unique identifier for the integration registration
	Name string
	// Description is a human readable description of the integration registration
	// It helps to differentiate different instances of the same kind
	Description string
	// Registration Configuration, usually JSON marshalled
	Config []byte
	// Identifier to the external provider where any secret information is stored
	SecretName string
	CreatedAt  *time.Time
}

type IntegrationAndAttachment struct {
	*Integration
	*IntegrationAttachment
}

type IntegrationCreateOpts struct {
	// Unique name of the registration
	// used to declaratively reference the integration
	Name                          string
	Kind, Description, SecretName string
	OrgID                         uuid.UUID
	Config                        []byte
}

type IntegrationRepo interface {
	Create(ctx context.Context, opts *IntegrationCreateOpts) (*Integration, error)
	List(ctx context.Context, orgID uuid.UUID) ([]*Integration, error)
	FindByIDInOrg(ctx context.Context, orgID, ID uuid.UUID) (*Integration, error)
	FindByNameInOrg(ctx context.Context, orgID uuid.UUID, ID string) (*Integration, error)
	SoftDelete(ctx context.Context, ID uuid.UUID) error
}

type IntegrationAttachmentRepo interface {
	Create(ctx context.Context, integrationID, workflowID uuid.UUID, config []byte) (*IntegrationAttachment, error)
	List(ctx context.Context, orgID uuid.UUID, opts *ListAttachmentsOpts) ([]*IntegrationAndAttachment, error)
	FindByIDInOrg(ctx context.Context, orgID, ID uuid.UUID) (*IntegrationAttachment, error)
	SoftDelete(ctx context.Context, ID uuid.UUID) error
}

type IntegrationUseCase struct {
	integrationRepo  IntegrationRepo
	integrationARepo IntegrationAttachmentRepo
	workflowRepo     WorkflowRepo
	credsRW          credentials.ReaderWriter
	logger           *log.Helper
}

type NewIntegrationUseCaseOpts struct {
	IRepo   IntegrationRepo
	IaRepo  IntegrationAttachmentRepo
	WfRepo  WorkflowRepo
	CredsRW credentials.ReaderWriter
	Logger  log.Logger
}

func NewIntegrationUseCase(opts *NewIntegrationUseCaseOpts) *IntegrationUseCase {
	if opts.Logger == nil {
		opts.Logger = log.NewStdLogger(io.Discard)
	}

	return &IntegrationUseCase{opts.IRepo, opts.IaRepo, opts.WfRepo, opts.CredsRW, servicelogger.ScopedHelper(opts.Logger, "biz/integration")}
}

// The errors of an integration can hold details of the service it connects to,
// and text that the service returned, so users get these messages instead.
const (
	errMsgIntegrationRegister = "the integration could not be registered: check its settings and credentials, and that Chainloop can reach the service"
	errMsgIntegrationAttach   = "the integration could not be attached: check its settings, and that Chainloop can reach the service"
)

// integrationErrorCategory returns a fixed name for the cause of an integration
// error. Log it instead of the error, whose text can hold credentials. It matches
// on the text because the error of a plugin loses its type over gRPC.
func integrationErrorCategory(err error) string {
	categories := []struct{ text, name string }{
		{netguard.ErrBlockedTarget.Error(), "blocked_target"},
		{"no such host", "host_not_found"},
		{"connection refused", "connection_refused"},
		{"i/o timeout", "timeout"},
		{context.DeadlineExceeded.Error(), "timeout"},
		{"x509: ", "tls_certificate"},
	}

	for _, c := range categories {
		if strings.Contains(err.Error(), c.text) {
			return c.name
		}
	}

	return "other"
}

// Persist the secret and integration with its configuration in the database
func (uc *IntegrationUseCase) RegisterAndSave(ctx context.Context, orgID, name, description string, i sdk.FanOut, regConfig *structpb.Struct) (*Integration, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.RegisterAndSave")
	defer span.End()

	if name == "" {
		return nil, NewErrValidationStr("name is required")
	}

	// validate format of the name
	if err := ValidateIsDNS1123(name); err != nil {
		return nil, NewErrValidation(err)
	}

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// 1 - Extract JSON from proto struct
	pluginRequest, err := regConfig.MarshalJSON()
	if err != nil {
		return nil, NewErrValidation(err)
	}

	// 2 - validate JSON against the schema
	if err := sdk.ValidateRegistrationRequest(i, pluginRequest); err != nil {
		return nil, NewErrValidation(err)
	}

	// Read it before the registration, because a plugin that stops has no description
	kind := i.Describe().ID
	registrationResponse, err := i.Register(ctx, &sdk.RegistrationRequest{Payload: pluginRequest})
	if err != nil {
		uc.logger.Warnw("msg", "integration registration failed", "kind", kind, "orgID", orgID, "category", integrationErrorCategory(err))
		return nil, NewErrValidationStr(errMsgIntegrationRegister)
	}

	var secretID string
	if registrationResponse.Credentials != nil {
		// Create the secret in the external secrets manager
		secretID, err = uc.credsRW.SaveCredentials(ctx, orgID, registrationResponse.Credentials)
		if err != nil {
			return nil, fmt.Errorf("saving credentials: %w", err)
		}
	}

	// Persist the integration configuration
	reg, err := uc.integrationRepo.Create(ctx, &IntegrationCreateOpts{
		Name:  name,
		OrgID: orgUUID, Kind: kind, Description: description,
		SecretName: secretID, Config: registrationResponse.Configuration,
	})
	if err != nil {
		if IsErrAlreadyExists(err) {
			return nil, NewErrAlreadyExistsStr("name already taken")
		}

		return nil, fmt.Errorf("failed to register integration: %w", err)
	}

	return reg, nil
}

type AttachOpts struct {
	IntegrationID, WorkflowID, OrgID string
	// The integration that is being attached
	FanOutIntegration sdk.FanOut
	// The attachment configuration
	AttachmentConfig *structpb.Struct
}

// - Integration and workflows exists in current organization
// - Run specific validation for the integration
// - Persist integration attachment
func (uc *IntegrationUseCase) AttachToWorkflow(ctx context.Context, opts *AttachOpts) (*IntegrationAttachment, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.AttachToWorkflow")
	defer span.End()

	if opts.FanOutIntegration == nil {
		return nil, NewErrValidation(errors.New("integration not provided"))
	}

	orgUUID, err := uuid.Parse(opts.OrgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	workflowUUID, err := uuid.Parse(opts.WorkflowID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// Get workflow in the scope of this organization
	wf, err := uc.workflowRepo.GetOrgScoped(ctx, orgUUID, workflowUUID)
	if err != nil {
		return nil, err
	} else if wf == nil {
		return nil, NewErrNotFound("workflow")
	}

	integrationUUID, err := uuid.Parse(opts.IntegrationID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	// Make sure that the integration is from this org
	integration, err := uc.integrationRepo.FindByIDInOrg(ctx, orgUUID, integrationUUID)
	if err != nil {
		return nil, err
	} else if integration == nil {
		return nil, NewErrNotFound("integration")
	}

	// Retrieve credentials from the external secrets manager
	creds := &sdk.Credentials{}
	if integration.SecretName != "" {
		if err := uc.credsRW.ReadCredentials(ctx, integration.SecretName, creds); err != nil {
			return nil, fmt.Errorf("reading credentials: %w", err)
		}
	}

	// 1 - Extract JSON from struct
	pluginRequest, err := opts.AttachmentConfig.MarshalJSON()
	if err != nil {
		return nil, NewErrValidation(err)
	}

	// 2 - validate JSON against the schema
	if err := sdk.ValidateAttachmentRequest(opts.FanOutIntegration, pluginRequest); err != nil {
		return nil, NewErrValidation(err)
	}

	// Execute integration pre-attachment logic
	attachResponse, err := opts.FanOutIntegration.Attach(ctx,
		&sdk.AttachmentRequest{
			Payload:          pluginRequest,
			RegistrationInfo: &sdk.RegistrationResponse{Credentials: creds, Configuration: integration.Config},
		})
	if err != nil {
		uc.logger.Warnw("msg", "integration attachment failed", "kind", integration.Kind, "orgID", opts.OrgID, "integrationID", opts.IntegrationID, "category", integrationErrorCategory(err))
		return nil, NewErrValidationStr(errMsgIntegrationAttach)
	}

	// Persist the attachment
	attachment, err := uc.integrationARepo.Create(ctx, integrationUUID, workflowUUID, attachResponse.Configuration)
	if err != nil {
		return nil, fmt.Errorf("persisting attachment: %w", err)
	}

	return attachment, nil
}

func (uc *IntegrationUseCase) List(ctx context.Context, orgID string) ([]*Integration, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.List")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.integrationRepo.List(ctx, orgUUID)
}

func (uc *IntegrationUseCase) FindByIDInOrg(ctx context.Context, orgID, id string) (*Integration, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.FindByIDInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	uuid, err := uuid.Parse(id)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.integrationRepo.FindByIDInOrg(ctx, orgUUID, uuid)
}

func (uc *IntegrationUseCase) FindByNameInOrg(ctx context.Context, orgID, name string) (*Integration, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.FindByNameInOrg")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	return uc.integrationRepo.FindByNameInOrg(ctx, orgUUID, name)
}

func (uc *IntegrationUseCase) Delete(ctx context.Context, orgID, integrationID string) error {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.Delete")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	integrationUUID, err := uuid.Parse(integrationID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	uc.logger.Infow("msg", "deleting integration", "ID", integrationID)
	// Make sure that the integration is from this org and it has not associated workflows
	integration, err := uc.integrationRepo.FindByIDInOrg(ctx, orgUUID, integrationUUID)
	if err != nil {
		return err
	} else if integration == nil {
		return NewErrNotFound("integration")
	}

	if integration.SecretName != "" {
		uc.logger.Infow("msg", "deleting integration external secrets", "ID", integrationID, "secretName", integration.SecretName)
		if err := uc.credsRW.DeleteCredentials(ctx, integration.SecretName); err != nil {
			uc.logger.Warnw("msg", "can't delete credentials", "name", integration.SecretName, "err", err)
		}
	}

	uc.logger.Infow("msg", "integration deleted", "ID", integrationID)
	// Check that the workflow to delete belongs to the provided organization
	return uc.integrationRepo.SoftDelete(ctx, integrationUUID)
}

type ListAttachmentsOpts struct {
	// limit search for a particular workflow
	WorkflowID *uuid.UUID
	// limit search in a list of projects. Note that `nil` is no filter
	ProjectIDs []uuid.UUID
}

// List attachments returns the list of attachments for a given organization and optionally workflow
func (uc *IntegrationUseCase) ListAttachments(ctx context.Context, orgID string, opts *ListAttachmentsOpts) ([]*IntegrationAndAttachment, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.ListAttachments")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return nil, NewErrInvalidUUID(err)
	}

	if opts != nil && opts.WorkflowID != nil {
		// We check that the workflow belongs to the provided organization
		// This check is mostly informative to the user
		wf, err := uc.workflowRepo.GetOrgScoped(ctx, orgUUID, *opts.WorkflowID)
		if err != nil {
			return nil, err
		} else if wf == nil {
			return nil, NewErrNotFound("workflow")
		}
		if opts.ProjectIDs != nil {
			if !slices.Contains(opts.ProjectIDs, wf.ProjectID) {
				return nil, NewErrNotFound("project")
			}
		}
	}

	return uc.integrationARepo.List(ctx, orgUUID, opts)
}

// Detach integration from workflow
func (uc *IntegrationUseCase) Detach(ctx context.Context, orgID, attachmentID string) error {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.Detach")
	defer span.End()

	orgUUID, err := uuid.Parse(orgID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	attachmentUUID, err := uuid.Parse(attachmentID)
	if err != nil {
		return NewErrInvalidUUID(err)
	}

	// Make sure that the attachment is part of the provided organization
	if attachment, err := uc.integrationARepo.FindByIDInOrg(ctx, orgUUID, attachmentUUID); err != nil {
		return err
	} else if attachment == nil {
		return NewErrNotFound("attachment")
	}

	return uc.integrationARepo.SoftDelete(ctx, attachmentUUID)
}

func (uc *IntegrationUseCase) GetAttachment(ctx context.Context, orgID, attID uuid.UUID) (*IntegrationAttachment, error) {
	ctx, span := otelx.Start(ctx, integrationTracer, "IntegrationUseCase.GetAttachment")
	defer span.End()

	attachment, err := uc.integrationARepo.FindByIDInOrg(ctx, orgID, attID)
	if err != nil {
		return nil, err
	} else if attachment == nil {
		return nil, NewErrNotFound("attachment")
	}

	return attachment, nil
}
