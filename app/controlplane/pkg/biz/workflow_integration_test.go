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

package biz_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/pagination"

	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	"github.com/chainloop-dev/chainloop/pkg/jsonfilter"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

func (s *workflowIntegrationTestSuite) TestContractLatestAvailable() {
	ctx := context.Background()
	var workflow *biz.Workflow
	var err error
	s.Run("by default is 1", func() {
		workflow, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			Description: description, Name: "name", Team: "team", Project: "project", OrgID: s.org.ID})
		require.NoError(s.T(), err)
		s.Equal(1, workflow.ContractRevisionLatest)
	})

	s.Run("it will increment if the contract is updated", func() {
		contract, err := s.WorkflowContract.FindByIDInOrg(ctx, s.org.ID, workflow.ContractID.String())
		require.NoError(s.T(), err)

		c := &v1.CraftingSchema{
			SchemaVersion: "v1",
			Runner:        &v1.CraftingSchema_Runner{Type: v1.CraftingSchema_Runner_CIRCLECI_BUILD},
		}
		rawSchema, err := biz.SchemaToRawContract(c)
		require.NoError(s.T(), err)

		_, err = s.WorkflowContract.Update(ctx, s.org.ID, contract.Name, &biz.WorkflowContractUpdateOpts{RawSchema: rawSchema.Raw})
		s.NoError(err)

		workflow, err := s.Workflow.FindByID(ctx, workflow.ID.String())
		s.NoError(err)
		s.Equal(2, workflow.ContractRevisionLatest)
	})
}

func (s *workflowIntegrationTestSuite) TestView() {
	s.Run("finds by id in org", func() {
		wf, err := s.Workflow.FindByIDInOrg(context.TODO(), s.org.ID, s.wf.ID.String())
		s.NoError(err)
		s.Equal(s.wf.ID, wf.ID)
	})

	s.Run("finds by name in org", func() {
		wf, err := s.Workflow.FindByNameInOrg(context.TODO(), s.org.ID, s.wf.Project, s.wf.Name)
		s.NoError(err)
		s.Equal(s.wf.ID, wf.ID)
	})

	s.Run("fails if workflow belongs to a different org", func() {
		org2, err := s.Organization.CreateWithRandomName(context.Background())
		require.NoError(s.T(), err)

		_, err = s.Workflow.FindByNameInOrg(context.TODO(), org2.ID, s.wf.Project, s.wf.Name)
		s.Error(err)
	})
}

func (s *workflowIntegrationTestSuite) TestCreateDuplicatedName() {
	ctx := context.Background()

	const workflowName = "name"
	existingWorkflow, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: workflowName, Project: "project"})
	require.NoError(s.T(), err)

	s.Run("can't create a workflow with the same name in the same project", func() {
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: workflowName, Project: "project"})
		s.ErrorContains(err, "already exists")
	})

	s.Run("but can do it in another project", func() {
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: workflowName, Project: "another-project"})
		s.NoError(err)
	})

	s.Run("but if we delete it we can", func() {
		err = s.Workflow.Delete(ctx, s.org.ID, existingWorkflow.ID.String())
		require.NoError(s.T(), err)

		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: workflowName, Project: "project"})
		require.NoError(s.T(), err)
	})
}

func (s *workflowIntegrationTestSuite) TestCreate() {
	ctx := context.Background()
	const project = "project"
	testCases := []struct {
		name       string
		opts       *biz.WorkflowCreateOpts
		wantErrMsg string
		// wantContractName asserts which contract the workflow ends up
		// attached to. Empty skips the check, since the default contract name
		// is derived from the project and workflow names.
		wantContractName string
	}{
		{
			name:       "org missing",
			opts:       &biz.WorkflowCreateOpts{Name: "name", Project: project},
			wantErrMsg: "required",
		},
		{
			name:       "name missing",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Project: project},
			wantErrMsg: "required",
		},
		{
			name:       "project missing",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name"},
			wantErrMsg: "required",
		},
		{
			name:       "invalid name",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "this/not/valid", Project: project},
			wantErrMsg: "RFC 1123",
		},
		{
			name:       "another invalid name",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "this-not Valid", Project: project},
			wantErrMsg: "RFC 1123",
		},
		{
			name:       "invalid project name",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "valid", Project: "this-not Valid"},
			wantErrMsg: "RFC 1123",
		},
		{
			name: "non-existing contract will create it",
			opts: &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name", Project: project},
		},
		{
			name:             "it can connect to existing contract by providing its name",
			opts:             &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, ContractName: "contract-1"},
			wantContractName: "contract-1",
		},
		{
			// What `chainloop trace init` relies on: an org-level contract can
			// be attached while the project is still being created.
			name:             "an org-level contract can be attached to a workflow in a brand-new project",
			opts:             &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name4", Project: "brand-new-project", ContractName: "contract-1"},
			wantContractName: "contract-1",
		},
		{
			name: "can create it with just the name, the project and the org",
			opts: &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name3", Project: project},
		},
		{
			name: "with all items",
			opts: &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "another-name", Project: "project", Team: "team", Description: "description"},
		},
		{
			name:       "implicit creation blocked when organization prevents it",
			opts:       &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "blocked-workflow", Project: "blocked-project", ImplicitCreation: true},
			wantErrMsg: "implicit workflow and project creation is disabled",
		},
		{
			name: "explicit creation allowed even when organization prevents implicit creation",
			opts: &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "allowed-workflow", Project: "allowed-project", ImplicitCreation: false},
		},
	}

	// Create one contract for testing
	_, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{Name: "contract-1", OrgID: s.org.ID})
	s.Require().NoError(err)

	// Enable implicit workflow creation prevention for testing
	orgID, _ := uuid.Parse(s.org.ID)
	_, _, err = s.Repos.OrganizationRepo.Update(ctx, orgID, &biz.OrganizationUpdateOpts{
		PreventImplicitWorkflowCreation: toPtrBool(true),
	})
	s.Require().NoError(err)

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			got, err := s.Workflow.Create(ctx, tc.opts)
			if tc.wantErrMsg != "" {
				s.ErrorContains(err, tc.wantErrMsg)
				return
			}

			require.NoError(s.T(), err)
			s.NotEmpty(got.ID)
			s.NotEmpty(got.CreatedAt)
			s.Equal(tc.opts.Name, got.Name)
			s.Equal(tc.opts.Description, got.Description)
			s.Equal(tc.opts.Team, got.Team)
			s.Equal(tc.opts.Project, got.Project)
			s.NotEmpty(got.ContractID)
			s.NotEmpty(got.ContractName)
			if tc.wantContractName != "" {
				s.Equal(tc.wantContractName, got.ContractName)
			}
			// There is a project version created
			pv, err := s.ProjectVersion.FindByProjectAndVersion(ctx, got.ProjectID.String(), biz.DefaultVersionName)
			s.NoError(err)
			s.NotNil(pv)
		})
	}
}

// TestCreateWithWorkflowTemplate verifies that the platform workflow template reference given
// at creation time is persisted and read back. The reference is opaque: the control plane has no
// workflow_template table, so an arbitrary UUID is accepted and never dereferenced.
func (s *workflowIntegrationTestSuite) TestCreateWithWorkflowTemplate() {
	ctx := context.Background()
	templateID := uuid.New()

	s.Run("the template reference is persisted and read back", func() {
		wf, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID: s.org.ID, Name: "templated-workflow", Project: "templated-project",
			WorkflowTemplateID: &templateID,
		})
		require.NoError(s.T(), err)
		s.Require().NotNil(wf.WorkflowTemplateID)
		s.Equal(templateID, *wf.WorkflowTemplateID)

		found, err := s.Workflow.FindByID(ctx, wf.ID.String())
		require.NoError(s.T(), err)
		s.Require().NotNil(found.WorkflowTemplateID)
		s.Equal(templateID, *found.WorkflowTemplateID)
	})

	s.Run("it stays unset when no template is given", func() {
		wf, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID: s.org.ID, Name: "plain-workflow", Project: "templated-project",
		})
		require.NoError(s.T(), err)
		s.Nil(wf.WorkflowTemplateID)

		found, err := s.Workflow.FindByID(ctx, wf.ID.String())
		require.NoError(s.T(), err)
		s.Nil(found.WorkflowTemplateID)
	})
}

// TestCreateWithProjectScopedContract verifies that a project-scoped contract can be used
// when creating a workflow in the same project, and is rejected for different projects.
func (s *workflowIntegrationTestSuite) TestCreateWithProjectScopedContract() {
	ctx := context.Background()
	const projectName = "scoped-project"

	// Create the project by creating a workflow in it first
	wf, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
		OrgID: s.org.ID, Name: "initial-wf", Project: projectName,
	})
	s.Require().NoError(err)

	// Create a contract scoped to this project
	contract, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{
		OrgID:     s.org.ID,
		Name:      "scoped-contract",
		ProjectID: &wf.ProjectID,
	})
	s.Require().NoError(err)
	s.Require().NotNil(contract)

	s.Run("succeeds when project name matches the contract scope", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID:        s.org.ID,
			Name:         "new-wf",
			Project:      projectName,
			ContractName: contract.Name,
		})
		s.NoError(err)
	})

	s.Run("fails when creating workflow in a different project", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID:        s.org.ID,
			Name:         "other-wf",
			Project:      "other-project",
			ContractName: contract.Name,
		})
		s.ErrorContains(err, "scoped to a different project")
	})

	s.Run("fails when the default contract of the workflow is scoped to a different project (spec issue-3644 R-010)", func() {
		// The default contract of workflow "default-wf" in project "other-project" is "other-project-default-wf"
		_, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{
			OrgID:     s.org.ID,
			Name:      "other-project-default-wf",
			ProjectID: &wf.ProjectID,
		})
		s.Require().NoError(err)

		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID:   s.org.ID,
			Name:    "default-wf",
			Project: "other-project",
		})
		s.ErrorContains(err, "scoped to a different project")
	})

	s.Run("succeeds after the original project is soft-deleted and a new one with the same name is created", func() {
		// Simulate the bug: soft-delete the original project so the next workflow creation
		// creates a new project with the same name but a different UUID.
		err := s.Data.DB.Project.UpdateOneID(wf.ProjectID).SetDeletedAt(time.Now()).Exec(ctx)
		s.Require().NoError(err)

		// Creating the workflow triggers a project upsert that creates a new project (new UUID)
		// because the old one is soft-deleted and doesn't conflict on the partial index.
		// The contract still references the old project UUID, so the scope check must compare
		// by name to allow this.
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
			OrgID:        s.org.ID,
			Name:         "recovered-wf",
			Project:      projectName,
			ContractName: contract.Name,
		})
		s.NoError(err)
	})
}

// Spec issue-3644 R-010: a workflow update cannot attach a contract of a different project.
func (s *workflowIntegrationTestSuite) TestUpdateWithProjectScopedContract() {
	ctx := context.Background()

	wfA, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "wf-a", Project: "project-a"})
	s.Require().NoError(err)
	wfB, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "wf-b", Project: "project-b"})
	s.Require().NoError(err)

	contractA, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{OrgID: s.org.ID, Name: "contract-a", ProjectID: &wfA.ProjectID})
	s.Require().NoError(err)
	orgContract, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{OrgID: s.org.ID, Name: "org-contract"})
	s.Require().NoError(err)

	testCases := []struct {
		name       string
		workflow   *biz.Workflow
		contract   *biz.WorkflowContract
		wantErrMsg string
	}{
		{
			name:     "a contract of the same project",
			workflow: wfA,
			contract: contractA,
		},
		{
			name:     "an organization-level contract",
			workflow: wfB,
			contract: orgContract,
		},
		{
			name:       "a contract of a different project",
			workflow:   wfB,
			contract:   contractA,
			wantErrMsg: "scoped to a different project",
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			got, err := s.Workflow.Update(ctx, s.org.ID, tc.workflow.ID.String(), &biz.WorkflowUpdateOpts{ContractID: toPtrS(tc.contract.ID.String())})
			if tc.wantErrMsg != "" {
				s.ErrorContains(err, tc.wantErrMsg)
				return
			}

			s.Require().NoError(err)
			s.Equal(tc.contract.ID, got.ContractID)
		})
	}
}

func (s *workflowIntegrationTestSuite) TestUpdate() {
	ctx := context.Background()
	const (
		name        = "test-workflow"
		team        = "test team"
		project     = "test-project"
		description = "test description"
	)

	org2, err := s.Organization.CreateWithRandomName(context.Background())
	require.NoError(s.T(), err)
	workflow, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Name: name, OrgID: s.org.ID, Project: project})
	require.NoError(s.T(), err)

	// Create two contracts in two different orgs
	contract1, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{Name: "contract-1", OrgID: s.org.ID})
	require.NoError(s.T(), err)
	contract2, err := s.WorkflowContract.Create(ctx, &biz.WorkflowContractCreateOpts{Name: "contract-2", OrgID: org2.ID})
	require.NoError(s.T(), err)

	s.Run("can't update if no changes are provided", func() {
		got, err := s.Workflow.Update(ctx, org2.ID, workflow.ID.String(), nil)
		s.True(biz.IsErrValidation(err))
		s.Error(err)
		s.Nil(got)
	})

	s.Run("can't update a workflow in another org", func() {
		got, err := s.Workflow.Update(ctx, org2.ID, workflow.ID.String(), &biz.WorkflowUpdateOpts{Description: toPtrS("new description")})
		s.True(biz.IsNotFound(err))
		s.Error(err)
		s.Nil(got)
	})

	testCases := []struct {
		name string
		// if not set, it will use the workflow we create on each run
		id         string
		updates    *biz.WorkflowUpdateOpts
		want       *biz.Workflow
		wantErr    bool
		wantErrMsg string
	}{
		{
			name:    "non existing workflow",
			id:      uuid.NewString(),
			updates: &biz.WorkflowUpdateOpts{Description: toPtrS("new description")},
			wantErr: true,
		},
		{
			name:    "invalid uuid",
			id:      "deadbeef",
			updates: &biz.WorkflowUpdateOpts{Description: toPtrS("new description")},
			wantErr: true,
		},
		{
			name:       "no updates",
			wantErr:    true,
			wantErrMsg: "no updates provided",
		},
		{
			name:    "update description",
			updates: &biz.WorkflowUpdateOpts{Description: toPtrS("new description")},
			want:    &biz.Workflow{Description: "new description", Team: team, Project: project},
		},
		{
			name:    "update all options",
			updates: &biz.WorkflowUpdateOpts{Team: toPtrS("new team")},
			want:    &biz.Workflow{Description: description, Team: "new team", Project: "test-project"},
		},
		{
			name:    "can update contract",
			updates: &biz.WorkflowUpdateOpts{ContractID: toPtrS(contract1.ID.String())},
			want:    &biz.Workflow{Description: description, Team: team, Project: project, ContractID: contract2.ID},
		},
		{
			name:    "can not update contract in another org",
			updates: &biz.WorkflowUpdateOpts{ContractID: toPtrS(contract2.ID.String())},
			wantErr: true,
		},
		{
			name:    "but other opts can",
			updates: &biz.WorkflowUpdateOpts{Team: toPtrS(""), Description: toPtrS("")},
			want:    &biz.Workflow{Team: "", Project: "test-project", Description: ""},
		},
	}

	for i, tc := range testCases {
		s.Run(tc.name, func() {
			wfName := fmt.Sprintf("%s-%d", name, i)
			workflow, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{Description: description, Name: wfName, Team: team, Project: project, OrgID: s.org.ID})
			require.NoError(s.T(), err)

			workflowID := tc.id
			if workflowID == "" {
				workflowID = workflow.ID.String()
			}

			got, err := s.Workflow.Update(ctx, s.org.ID, workflowID, tc.updates)
			if tc.wantErr {
				s.Error(err)
				if tc.wantErrMsg != "" {
					s.Contains(err.Error(), tc.wantErrMsg)
				}

				return
			}
			s.NoError(err)

			if diff := cmp.Diff(tc.want, got,
				cmpopts.IgnoreFields(biz.Workflow{}, "Name", "CreatedAt", "ID", "OrgID", "ContractName", "ContractID", "ContractRevisionLatest", "ProjectID"),
			); diff != "" {
				s.Failf("mismatch (-want +got):\n%s", diff)
			}

			s.NotEqual(uuid.Nil, got.ProjectID)

			if tc.want.Name != "" {
				s.Equal(tc.want.Name, got.Name)
			} else {
				s.Equal(wfName, got.Name)
			}
		})
	}
}

func (s *workflowListIntegrationTestSuite) TestList() {
	ctx := context.Background()
	const project = "project"
	const team = "team"
	const description = "description"

	s.Run("no workflows", func() {
		workflows, _, err := s.Workflow.List(ctx, s.org.ID, nil, nil)
		s.NoError(err)
		s.Empty(workflows)
	})

	s.Run("list workflows without filters and pagination", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, nil, nil)
		s.NoError(err)
		s.Len(workflows, 2)
	})

	s.Run("list workflows with workflow name filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowName: "name1"}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflows with description filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: "this is a different description"})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowDescription: "different"}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflows with description and workflow name filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: "this is a different description for name2"})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowName: "name2", WorkflowDescription: "name2"}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflows with description, workflow name and team filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: "this is a different description for workflow"})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowName: "different", WorkflowDescription: "different", WorkflowTeam: "different"}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflows with workflow team filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: "other-team", Description: description})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowTeam: team}, nil)
		s.NoError(err)
		s.Len(workflows, 2)
	})

	s.Run("list workflows with workflow project name filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: "other-project", Team: team, Description: description})
		require.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowProjectNames: []string{"other-project"}}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflows with workflow run runner type filter", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		w, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)

		// Find contract revision
		contractVersion, err := s.TestingUseCases.WorkflowContract.Describe(ctx, s.org.ID, w.ContractID.String(), 0)
		assert.NoError(s.T(), err)
		assert.NotNil(s.T(), contractVersion)

		// Create a CAS backend
		casBackend, err := s.TestingUseCases.CASBackend.CreateOrUpdate(ctx, s.org.ID, "repo", "username", "pass", backendType, true)
		assert.NoError(s.T(), err)
		assert.NotNil(s.T(), casBackend)

		// Create the workflow run
		wfRun, err := s.TestingUseCases.WorkflowRun.Create(ctx,
			&biz.WorkflowRunCreateOpts{
				WorkflowID: w.ID.String(), ContractRevision: contractVersion, CASBackendID: casBackend.ID,
				ProjectVersion: version1, RunnerType: "GITHUB_ACTION",
			})
		assert.NoError(s.T(), err)
		assert.NotNil(s.T(), wfRun)

		// Update the workflow run
		err = s.TestingUseCases.WorkflowRun.MarkAsFinished(ctx, wfRun.ID.String(), biz.WorkflowRunSuccess, "the-logs")
		assert.NoError(s.T(), err)

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, &biz.WorkflowListOpts{WorkflowRunRunnerType: "GITHUB_ACTION"}, nil)
		s.NoError(err)
		s.Len(workflows, 1)
	})

	s.Run("list workflow with pagination", func() {
		_, err := s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name1", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)
		_, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{OrgID: s.org.ID, Name: "name2", Project: project, Team: team, Description: description})
		require.NoError(s.T(), err)

		paginationOpts, err := pagination.NewOffsetPaginationOpts(0, 1)
		require.NoError(s.T(), err)

		workflows, count, err := s.Workflow.List(ctx, s.org.ID, nil, paginationOpts)
		s.NoError(err)
		s.Len(workflows, 1)
		s.Equal(2, count)
	})

	s.Run("rejects a JSON filter with an unsafe field path as a validation error", func() {
		opts := &biz.WorkflowListOpts{
			JSONFilters: []*jsonfilter.JSONFilter{
				{
					// SQL injection attempt: a single quote breaks out of the JSON path literal.
					FieldPath: "x'='x' OR (SELECT 1 FROM pg_sleep(2)) IS NOT NULL OR 'z",
					Operator:  jsonfilter.OpEQ,
					Value:     "true",
				},
			},
		}

		workflows, _, err := s.Workflow.List(ctx, s.org.ID, opts, nil)
		s.Error(err)
		s.True(biz.IsErrValidation(err), "unsafe field path must surface as a validation error, got: %v", err)
		s.Nil(workflows)
	})

	s.Run("accepts a JSON filter with a safe field path", func() {
		opts := &biz.WorkflowListOpts{
			JSONFilters: []*jsonfilter.JSONFilter{
				{FieldPath: "needsAttention", Operator: jsonfilter.OpEQ, Value: "true"},
			},
		}

		_, _, err := s.Workflow.List(ctx, s.org.ID, opts, nil)
		s.NoError(err)
	})
}

// Run the tests
func TestWorkflowUseCase(t *testing.T) {
	suite.Run(t, new(workflowIntegrationTestSuite))
	suite.Run(t, new(workflowListIntegrationTestSuite))
}

// Utility struct to hold the test suite
type workflowIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite
	org *biz.Organization
	wf  *biz.Workflow
}

func (s *workflowIntegrationTestSuite) SetupTest() {
	var err error
	assert := assert.New(s.T())
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T())

	ctx := context.Background()
	s.org, err = s.Organization.CreateWithRandomName(ctx)
	assert.NoError(err)

	s.wf, err = s.Workflow.Create(ctx, &biz.WorkflowCreateOpts{
		Name:    "my-workflow",
		Project: "my-project",
		OrgID:   s.org.ID,
	})
	assert.NoError(err)
}

// Utility struct to hold the test suite
type workflowListIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite
	org *biz.Organization
}

func (s *workflowListIntegrationTestSuite) SetupTest() {
	var err error
	assert := assert.New(s.T())

	credsWriter := creds.NewReaderWriter(s.T())
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, &credentials.OCIKeypair{Repo: "repo", Username: "username", Password: "pass"}).Return("stored-OCI-secret", nil)

	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	ctx := context.Background()
	s.org, err = s.Organization.CreateWithRandomName(ctx)
	assert.NoError(err)
}

func (s *workflowListIntegrationTestSuite) TearDownSubTest() {
	_, _ = s.Data.DB.Workflow.Delete().Exec(context.Background())
	_, _ = s.Data.DB.Project.Delete().Exec(context.Background())
	_, _ = s.Data.DB.WorkflowRun.Delete().Exec(context.Background())
	_, _ = s.Data.DB.CASBackend.Delete().Exec(context.Background())
	// The default contracts of the deleted workflows are scoped to the deleted projects
	_, _ = s.Data.DB.WorkflowContractVersion.Delete().Exec(context.Background())
	_, _ = s.Data.DB.WorkflowContract.Delete().Exec(context.Background())
}

func toPtrS(s string) *string {
	return &s
}

func toPtrBool(b bool) *bool {
	return &b
}

func toPtrDuration(d time.Duration) *time.Duration {
	return &d
}
