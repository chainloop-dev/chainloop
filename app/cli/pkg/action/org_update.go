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

package action

import (
	"context"
	"errors"
	"fmt"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
)

type OrgUpdate struct {
	cfg *ActionsOpts
}

func NewOrgUpdate(cfg *ActionsOpts) *OrgUpdate {
	return &OrgUpdate{cfg}
}

type NewOrgUpdateOpts struct {
	BlockOnPolicyViolation          *bool
	PoliciesAllowedHostnames        *[]string
	PreventImplicitWorkflowCreation *bool
	RestrictContractCreation        *bool
	// APITokenMaxDaysInactive is the maximum number of days a token can be inactive before auto-revocation.
	// 0 means disabled.
	APITokenMaxDaysInactive *int
	// EnableAIAgentCollector enables automatic AI agent config collection during attestation init
	EnableAIAgentCollector *bool
	// BlockAttestationsOnReleasedVersions rejects new attestations pushed to project versions that are already released
	BlockAttestationsOnReleasedVersions *bool
	// SkipRunnerEnvVars opts out of storing the environment variables automatically discovered by the CI runner in the attestation
	SkipRunnerEnvVars *bool
	// EnvVarRedaction sets the redaction of env var values in new attestations. nil means no change
	EnvVarRedaction *pb.EnvVarRedaction
	// NewName renames the organization. nil means no change
	NewName *string
}

func (action *OrgUpdate) Run(ctx context.Context, name string, opts *NewOrgUpdateOpts) (*OrgItem, error) {
	client := pb.NewOrganizationServiceClient(action.cfg.CPConnection)

	payload := &pb.OrganizationServiceUpdateRequest{
		Name:                                name,
		BlockOnPolicyViolation:              opts.BlockOnPolicyViolation,
		PreventImplicitWorkflowCreation:     opts.PreventImplicitWorkflowCreation,
		RestrictContractCreationToOrgAdmins: opts.RestrictContractCreation,
		EnableAiAgentCollector:              opts.EnableAIAgentCollector,
		BlockAttestationsOnReleasedVersions: opts.BlockAttestationsOnReleasedVersions,
		SkipRunnerEnvVars:                   opts.SkipRunnerEnvVars,
		EnvVarRedaction:                     opts.EnvVarRedaction,
		NewName:                             opts.NewName,
	}

	if opts.PoliciesAllowedHostnames != nil {
		payload.PoliciesAllowedHostnames = *opts.PoliciesAllowedHostnames
		payload.UpdatePoliciesAllowedHostnames = true
	}

	if opts.APITokenMaxDaysInactive != nil {
		v := *opts.APITokenMaxDaysInactive
		if v < 0 || v > 365 {
			return nil, fmt.Errorf("api_token_max_days_inactive must be between 0 and 365")
		}
		days := int32(v)
		payload.ApiTokenMaxDaysInactive = &days
	}

	resp, err := client.Update(ctx, payload)
	if err != nil {
		return nil, err
	}

	if err := checkRenamed(opts.NewName, resp.GetResult()); err != nil {
		return nil, err
	}

	return pbOrgItemToAction(resp.Result), nil
}

// checkRenamed fails when the organization in the response does not have the requested new name.
// An older control plane ignores the new name and returns the old one.
func checkRenamed(newName *string, org *pb.OrgItem) error {
	if newName == nil || org.GetName() == *newName {
		return nil
	}

	return errors.New("the control plane does not support renaming organizations")
}
