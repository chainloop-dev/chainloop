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

package crafter_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/unmarshal"
	"github.com/chainloop-dev/chainloop/internal/redaction"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter"
	v1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/statemanager/filesystem"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	mUploader "github.com/chainloop-dev/chainloop/pkg/casclient/mocks"

	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type crafterSuite struct {
	suite.Suite
	// initOpts
	workflowMetadata *v1.WorkflowMetadata
	repoPath         string
	repoHead         string
}

func (s *crafterSuite) TestInit() {
	testCases := []struct {
		name              string
		contractPath      string
		workingDir        string
		workflowMetadata  *v1.WorkflowMetadata
		wantErr           bool
		wantRepoDigest    bool
		dryRun            bool
		runnerEnvironment string
		runnerType        schemaapi.CraftingSchema_Runner_RunnerType
	}{
		{
			name:              "happy path inside a git repo",
			contractPath:      "testdata/contracts/empty_generic.yaml",
			workflowMetadata:  s.workflowMetadata,
			dryRun:            true,
			workingDir:        s.repoPath,
			wantRepoDigest:    true,
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED,
		},
		{
			name:              "happy path outside a git repo",
			contractPath:      "testdata/contracts/empty_generic.yaml",
			workflowMetadata:  s.workflowMetadata,
			workingDir:        s.T().TempDir(),
			dryRun:            true,
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED,
		},
		{
			name:             "missing metadata",
			contractPath:     "testdata/contracts/empty_generic.yaml",
			workflowMetadata: nil,
			wantErr:          true,
		},
		{
			name:              "required github action env (dry run)",
			contractPath:      "testdata/contracts/empty_github.yaml",
			workflowMetadata:  s.workflowMetadata,
			wantErr:           false,
			dryRun:            true,
			workingDir:        s.T().TempDir(),
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_GITHUB_ACTION,
		},
		{
			name:              "with annotations",
			contractPath:      "testdata/contracts/with_material_annotations.yaml",
			workflowMetadata:  s.workflowMetadata,
			workingDir:        s.T().TempDir(),
			dryRun:            true,
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED,
		},
		{
			name:              "V2 JSON happy path inside a git repo",
			contractPath:      "testdata/contracts/empty_generic_v2.json",
			workflowMetadata:  s.workflowMetadata,
			dryRun:            true,
			workingDir:        s.repoPath,
			wantRepoDigest:    true,
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED,
		},
		{
			name:              "V2 JSON with annotations",
			contractPath:      "testdata/contracts/with_material_annotations_v2.json",
			workflowMetadata:  s.workflowMetadata,
			workingDir:        s.T().TempDir(),
			dryRun:            true,
			runnerEnvironment: "unknown",
			runnerType:        schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			isV2Contract := strings.Contains(filepath.Base(tc.contractPath), "_v2")

			var c *testingCrafter
			var err error

			var contractV2 *schemaapi.CraftingSchemaV2
			var contract *schemaapi.CraftingSchema

			if isV2Contract {
				// Load V2 contract
				contractV2, err = loadSchemaV2(tc.contractPath)
				if err != nil {
					if tc.wantErr {
						s.Error(err)
						return
					}
					require.NoError(s.T(), err)
				}

				// Create a logger for testing
				testLogger := zerolog.New(zerolog.Nop()).Level(zerolog.Disabled)
				runner := crafter.NewRunner(schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED, "", &testLogger)

				c, err = newInitializedCrafterV2(s.T(), contractV2, tc.workflowMetadata, tc.dryRun, tc.workingDir, runner)
			} else {
				// Load V1 contract
				contract, err = loadSchema(tc.contractPath)
				if err != nil {
					if tc.wantErr {
						s.Error(err)
						return
					}
					require.NoError(s.T(), err)
				}

				// Create a logger for testing
				testLogger := zerolog.New(zerolog.Nop()).Level(zerolog.Disabled)
				runner := crafter.NewRunner(contract.GetRunner().GetType(), "", &testLogger)

				c, err = newInitializedCrafter(s.T(), tc.contractPath, tc.workflowMetadata, tc.dryRun, tc.workingDir, runner)
			}

			if tc.wantErr {
				s.Error(err)
				return
			}
			s.NoError(err)

			// Verify the crafting state was initialized correctly
			s.NotNil(c.CraftingState)
			s.NotNil(c.CraftingState.Attestation)
			s.NotNil(c.CraftingState.Attestation.InitializedAt)
			s.Equal(tc.dryRun, c.CraftingState.DryRun)

			if isV2Contract {
				// For V2 contracts, verify SchemaV2 is used
				s.NotNil(c.CraftingState.Schema)
				schemaV2, ok := c.CraftingState.Schema.(*v1.CraftingState_SchemaV2)
				s.True(ok, "Expected V2 schema to be used")
				s.NotNil(schemaV2.SchemaV2)
			} else {
				// For V1 contracts, verify InputSchema is used
				s.NotNil(c.CraftingState.Schema)
				inputSchema, ok := c.CraftingState.Schema.(*v1.CraftingState_InputSchema)
				s.True(ok, "Expected V1 input schema to be used")
				s.NotNil(inputSchema.InputSchema)
			}

			if tc.wantRepoDigest {
				s.NotNil(c.CraftingState.Attestation.Head)
				s.Equal(s.repoHead, c.CraftingState.Attestation.Head.Hash)
			}
		})
	}
}

// With PII redaction on, the head commit keeps its hash but stores the
// redacted author. With it off, the author stays as it is.
func (s *crafterSuite) TestInitPIIRedaction() {
	testCases := []struct {
		name      string
		redact    bool
		wantName  string
		wantEmail string
	}{
		{name: "redaction on", redact: true, wantName: envredaction.RedactedValue, wantEmail: envredaction.RedactedValue},
		{name: "redaction off", wantName: "John Doe", wantEmail: "john@doe.org"},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			contract, err := loadSchema("testdata/contracts/empty_generic.yaml")
			require.NoError(s.T(), err)

			statePath := fmt.Sprintf("%s/attestation.json", s.T().TempDir())
			c, err := crafter.NewCrafter(testingStateManager(s.T(), statePath), nil, crafter.WithWorkingDirPath(s.repoPath))
			require.NoError(s.T(), err)

			require.NoError(s.T(), c.Init(context.Background(), &crafter.InitOpts{
				SchemaV1: contract, WfInfo: s.workflowMetadata, DryRun: true,
				Runner: runners.NewGeneric(), PIIRedaction: tc.redact,
			}))

			head := c.CraftingState.GetAttestation().GetHead()
			s.Equal(s.repoHead, head.GetHash())
			s.Equal(tc.wantName, head.GetAuthorName())
			s.Equal(tc.wantEmail, head.GetAuthorEmail())
			s.Equal(tc.redact, c.CraftingState.GetAttestation().GetPiiRedaction())
		})
	}
}

// Only the crafter sets the PII redaction mark of a PR info material: a runtime
// annotation can neither set it nor keep it when the crafter did not redact.
func (s *crafterSuite) TestAddMaterialPRInfoPIIRedactionMark() {
	const evidence = `{"chainloop.material.evidence.id":"CHAINLOOP_PR_INFO","schema":"https://schemas.chainloop.dev/prinfo/1.3/pr-info.schema.json",` +
		`"data":{"platform":"github","type":"pull_request","number":"1","url":"https://github.com/org/repo/pull/1","author":{"login":"jdoe","type":"User"}}}`

	testCases := []struct {
		name     string
		redact   bool
		wantMark bool
	}{
		{name: "redaction on sets the mark", redact: true, wantMark: true},
		{name: "redaction off drops a runtime mark"},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "pr-info.json")
			require.NoError(s.T(), os.WriteFile(path, []byte(evidence), 0o600))

			c, err := newInitializedCrafter(s.T(), "testdata/contracts/empty_generic.yaml", &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
			require.NoError(s.T(), err)
			c.CraftingState.Attestation.PiiRedaction = tc.redact

			m, err := c.AddMaterialContractFree(context.Background(), "",
				schemaapi.CraftingSchema_Material_CHAINLOOP_PR_INFO.String(), "pr", path,
				&casclient.CASBackend{Name: "inline"},
				map[string]string{v1.AnnotationMaterialPIIRedacted: v1.AnnotationValueTrue})
			require.NoError(s.T(), err)

			_, marked := m.Annotations[v1.AnnotationMaterialPIIRedacted]
			s.Equal(tc.wantMark, marked)
			s.Equal(tc.redact, strings.Contains(string(m.GetArtifact().GetContent()), envredaction.RedactedValue))
		})
	}
}

func (s *crafterSuite) TestInitPRMode() {
	// PR mode sets the chainloop.dev/is-pull-request=true annotation on the
	// attestation. When PR mode is off, no such annotation is present.
	testCases := []struct {
		name           string
		prMode         bool
		wantAnnotation bool
	}{
		{
			name:           "PR mode on sets the is-pull-request annotation",
			prMode:         true,
			wantAnnotation: true,
		},
		{
			name:           "PR mode off does not set the annotation",
			prMode:         false,
			wantAnnotation: false,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			contract, err := loadSchema("testdata/contracts/empty_generic.yaml")
			require.NoError(s.T(), err)

			statePath := fmt.Sprintf("%s/attestation.json", s.T().TempDir())
			c, err := crafter.NewCrafter(testingStateManager(s.T(), statePath), nil)
			require.NoError(s.T(), err)

			testLogger := zerolog.New(zerolog.Nop()).Level(zerolog.Disabled)
			runner := crafter.NewRunner(schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED, "", &testLogger)

			require.NoError(s.T(), c.Init(context.Background(), &crafter.InitOpts{
				SchemaV1:      contract,
				SchemaV2:      nil,
				WfInfo:        s.workflowMetadata,
				DryRun:        true,
				AttestationID: "",
				Runner:        runner,
				PRMode:        tc.prMode,
			}))

			annotations := c.CraftingState.GetAttestation().GetAnnotations()
			if tc.wantAnnotation {
				s.Contains(annotations, crafter.AnnotationIsPullRequest)
				s.Equal("true", annotations[crafter.AnnotationIsPullRequest])
			} else {
				s.NotContains(annotations, crafter.AnnotationIsPullRequest)
			}
		})
	}
}

func (s *crafterSuite) TestInitContractEnforcement() {
	enforcedPolicies := &schemaapi.Policies{Gate: proto.Bool(true)}
	optOutV2 := &schemaapi.CraftingSchemaV2{Spec: &schemaapi.CraftingSchemaV2Spec{Policies: &schemaapi.Policies{Gate: proto.Bool(false)}}}

	testCases := []struct {
		name     string
		schemaV1 *schemaapi.CraftingSchema
		schemaV2 *schemaapi.CraftingSchemaV2
		org      bool
		want     bool
	}{
		{
			name:     "v1 contract without policies",
			schemaV1: &schemaapi.CraftingSchema{SchemaVersion: "v1"},
		},
		{
			name:     "v1 contract enforcing policies",
			schemaV1: &schemaapi.CraftingSchema{SchemaVersion: "v1", Policies: enforcedPolicies},
			want:     true,
		},
		{
			name:     "v2 contract with gate false",
			schemaV2: optOutV2,
		},
		{
			name:     "contract gate false does not relax organization enforcement",
			schemaV2: optOutV2,
			org:      true,
			want:     true,
		},
		{
			name:     "v2 contract enforcing policies",
			schemaV2: &schemaapi.CraftingSchemaV2{Spec: &schemaapi.CraftingSchemaV2Spec{Policies: enforcedPolicies}},
			want:     true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			statePath := fmt.Sprintf("%s/attestation.json", s.T().TempDir())
			c, err := crafter.NewCrafter(testingStateManager(s.T(), statePath), nil)
			require.NoError(s.T(), err)

			testLogger := zerolog.New(zerolog.Nop()).Level(zerolog.Disabled)
			runner := crafter.NewRunner(schemaapi.CraftingSchema_Runner_RUNNER_TYPE_UNSPECIFIED, "", &testLogger)

			require.NoError(s.T(), c.Init(context.Background(), &crafter.InitOpts{
				SchemaV1:               tc.schemaV1,
				SchemaV2:               tc.schemaV2,
				WfInfo:                 s.workflowMetadata,
				DryRun:                 true,
				Runner:                 runner,
				BlockOnPolicyViolation: tc.org,
			}))

			s.Equal(tc.want, c.CraftingState.GetAttestation().GetBlockOnPolicyViolation())
		})
	}
}

type testingCrafter struct {
	*crafter.Crafter
}

func testingStateManager(t *testing.T, statePath string) crafter.StateManager {
	stateManager, err := filesystem.New(statePath)
	require.NoError(t, err)
	return stateManager
}

func newInitializedCrafter(t *testing.T, contractPath string, wfMeta *v1.WorkflowMetadata,
	dryRun bool,
	workingDir string,
	runner crafter.SupportedRunner,
) (*testingCrafter, error) {
	opts := []crafter.NewOpt{}
	if workingDir != "" {
		opts = append(opts, crafter.WithWorkingDirPath(workingDir))
	}

	if runner == nil {
		runner = runners.NewGeneric()
	}

	statePath := fmt.Sprintf("%s/attestation.json", t.TempDir())
	c, err := crafter.NewCrafter(testingStateManager(t, statePath), nil, opts...)
	require.NoError(t, err)
	contract, err := loadSchema(contractPath)
	if err != nil {
		return nil, err
	}

	if err = c.Init(context.Background(), &crafter.InitOpts{
		SchemaV1: contract, WfInfo: wfMeta, DryRun: dryRun,
		AttestationID: "",
		Runner:        runner}); err != nil {
		return nil, err
	}

	return &testingCrafter{c}, nil
}

func newInitializedCrafterV2(t *testing.T, contractV2 *schemaapi.CraftingSchemaV2, wfMeta *v1.WorkflowMetadata,
	dryRun bool,
	workingDir string,
	runner crafter.SupportedRunner,
) (*testingCrafter, error) {
	opts := []crafter.NewOpt{}
	if workingDir != "" {
		opts = append(opts, crafter.WithWorkingDirPath(workingDir))
	}

	if runner == nil {
		runner = runners.NewGeneric()
	}

	statePath := fmt.Sprintf("%s/attestation.json", t.TempDir())
	c, err := crafter.NewCrafter(testingStateManager(t, statePath), nil, opts...)
	require.NoError(t, err)

	if err = c.Init(context.Background(), &crafter.InitOpts{
		SchemaV2: contractV2, WfInfo: wfMeta, DryRun: dryRun,
		AttestationID: "",
		Runner:        runner}); err != nil {
		return nil, err
	}

	return &testingCrafter{c}, nil
}

func (s *crafterSuite) TestLoadSchema() {
	want := &schemaapi.CraftingSchema{
		SchemaVersion: "v1",
		Runner: &schemaapi.CraftingSchema_Runner{
			Type: schemaapi.CraftingSchema_Runner_GITHUB_ACTION,
		},
	}

	testCases := []struct {
		name         string
		contractPath string
		want         *schemaapi.CraftingSchema
		wantErr      bool
	}{
		{
			name:         "yaml",
			contractPath: "testdata/contracts/empty_github.yaml",
			want:         want,
		},
		{
			name:         "json",
			contractPath: "testdata/contracts/empty_github.json",
			want:         want,
		},
		{
			name:         "unsupported",
			contractPath: "testdata/contracts/invalid.xml",
			wantErr:      true,
		},
		{
			name:         "non existing",
			contractPath: "testdata/contracts/invalid.yaml",
			wantErr:      true,
		},
		{
			name:         "V2 JSON contract should fail V1 parsing",
			contractPath: "testdata/contracts/empty_generic_v2.json",
			wantErr:      true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			got, err := loadSchema(tc.contractPath)
			if tc.wantErr {
				s.Error(err)
				return
			}

			if tc.want != nil {
				// Check state
				if ok := proto.Equal(tc.want, got); !ok {
					s.Fail(fmt.Sprintf("These two protobuf messages are not equal:\nexpected: %v\nactual:  %v", want, got))
				}
			}
		})
	}
}

func (s *crafterSuite) TestResolveEnvVars() {
	testCases := []struct {
		name string

		// Custom env variables to expose
		envVars map[string]string

		// Simulate that the crafting process is hapenning in a specific runner
		inGithubEnv  bool
		inJenkinsEnv bool

		// opt out of storing the auto-discovered runner env vars
		skipRunnerEnvVars bool
		// names of the env vars to redact, resolved by the control plane
		redactedEnvVars []string

		expectedError   string
		expectedEnvVars map[string]string
	}{
		{
			name:          "missing custom vars",
			inGithubEnv:   true,
			expectedError: "required env variables not present \"CUSTOM_VAR_1\"",
		}, {
			name:          "missing some github runner env",
			inGithubEnv:   true,
			expectedError: "error while resolving runner environment variables: environment variable GITHUB_ACTOR cannot be resolved\n",
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
				"GITHUB_ACTOR": "", // This is removing one necessary variable
			},
		}, {
			name:          "missing optional jenkins variable with no error",
			inJenkinsEnv:  true,
			expectedError: "",
			envVars: map[string]string{
				// Missing var: GIT_BRANCH
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			expectedEnvVars: map[string]string{
				// Missing var: GIT_BRANCH
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
				"JOB_NAME":     "some-job",
				"BUILD_URL":    "http://some-url",
				"WORKSPACE":    "/some/home/dir",
				"NODE_NAME":    "some-node",
			},
		}, {
			name:          "all optional jenkins variable with no error",
			inJenkinsEnv:  true,
			expectedError: "",
			envVars: map[string]string{
				"GIT_BRANCH":   "some-branch", // optional var 1
				"GIT_COMMIT":   "some-commit", // optional var 2
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			expectedEnvVars: map[string]string{
				"GIT_BRANCH":   "some-branch", // optional var 1
				"GIT_COMMIT":   "some-commit", // optional var 2
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
				"JOB_NAME":     "some-job",
				"BUILD_URL":    "http://some-url",
				"WORKSPACE":    "/some/home/dir",
				"NODE_NAME":    "some-node",
			},
		}, {
			name:              "skip runner env vars stores only the contract allow-list",
			inGithubEnv:       true,
			skipRunnerEnvVars: true,
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			// the auto-discovered GITHUB_* vars are not stored, only the explicit allow-list
			expectedEnvVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
		}, {
			name:              "skip runner env vars does not fail on missing runner vars",
			inGithubEnv:       true,
			skipRunnerEnvVars: true,
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
				// A required runner var is missing, but it must not fail since runner vars are skipped
				"GITHUB_ACTOR": "",
			},
			expectedEnvVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
		}, {
			name:            "identity env var redaction keeps the key and hides the value",
			inGithubEnv:     true,
			redactedEnvVars: runners.KnownIdentityEnvVars(),
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			expectedEnvVars: withGitHubEnv(map[string]string{
				"GITHUB_ACTOR": envredaction.RedactedValue,
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			}),
		}, {
			name:            "redaction applies to runner vars and the contract allow-list",
			inGithubEnv:     true,
			redactedEnvVars: []string{runnerNameVar, "CUSTOM_VAR_1"},
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			// only the names from the control plane are redacted, GITHUB_ACTOR stays
			expectedEnvVars: withGitHubEnv(map[string]string{
				runnerNameVar:  envredaction.RedactedValue,
				"CUSTOM_VAR_1": envredaction.RedactedValue,
				"CUSTOM_VAR_2": "custom_value_2",
			}),
		}, {
			name:              "redaction also applies when runner env vars are skipped",
			inGithubEnv:       true,
			skipRunnerEnvVars: true,
			redactedEnvVars:   []string{"CUSTOM_VAR_2"},
			envVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": "custom_value_2",
			},
			expectedEnvVars: map[string]string{
				"CUSTOM_VAR_1": "custom_value_1",
				"CUSTOM_VAR_2": envredaction.RedactedValue,
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			var runner crafter.SupportedRunner = runners.NewGeneric()
			contract := "testdata/contracts/with_env_vars.yaml"
			if tc.inGithubEnv {
				testLogger := zerolog.New(zerolog.Nop()).Level(zerolog.Disabled)
				gh := runners.NewGithubAction(s.T().Context(), &testLogger)
				// clear the optional vars that a real GitHub Actions run sets, for example on pull requests
				for _, v := range gh.ListEnvVars() {
					s.T().Setenv(v.Name, "")
				}
				s.T().Setenv("CI", "true")
				for k, v := range gitHubTestingEnvVars {
					s.T().Setenv(k, v)
				}
				runner = gh
			} else if tc.inJenkinsEnv {
				contract = "testdata/contracts/jenkins_with_env_vars.yaml"
				s.T().Setenv("JOB_NAME", "some-job")
				s.T().Setenv("BUILD_URL", "http://some-url")
				s.T().Setenv("WORKSPACE", "/some/home/dir")
				s.T().Setenv("NODE_NAME", "some-node")
				s.T().Setenv("JENKINS_HOME", "/some/home/dir")
				runner = runners.NewJenkinsJob()
			}

			// Customs env vars
			for k, v := range tc.envVars {
				s.T().Setenv(k, v)
			}

			c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, false, "", runner)
			require.NoError(s.T(), err)

			c.CraftingState.Attestation.SkipRunnerEnvVars = tc.skipRunnerEnvVars
			c.CraftingState.Attestation.RedactedEnvVars = tc.redactedEnvVars

			err = c.ResolveEnvVars(context.Background(), "")

			if tc.expectedError != "" {
				s.Error(err)
				actualError := err.Error()
				s.Equal(tc.expectedError, actualError)
				return
			}

			s.NoError(err)
			s.Equal(tc.expectedEnvVars, c.CraftingState.Attestation.EnvVars)
		})
	}
}

const runnerNameVar = "RUNNER_NAME"

var gitHubTestingEnvVars = map[string]string{
	"GITHUB_REPOSITORY":       "chainloop/chainloop",
	"GITHUB_RUN_ID":           "123",
	"GITHUB_ACTOR":            "chainloop",
	"GITHUB_REF":              "refs/heads/main",
	"GITHUB_REPOSITORY_OWNER": "chainloop",
	"GITHUB_SHA":              "1234567890",
	runnerNameVar:             "chainloop-runner",
	"RUNNER_OS":               "linux",
}

// withGitHubEnv returns the GitHub testing env vars with the overrides applied on top.
func withGitHubEnv(overrides map[string]string) map[string]string {
	out := maps.Clone(gitHubTestingEnvVars)
	maps.Copy(out, overrides)
	return out
}

func (s *crafterSuite) TestAlreadyInitialized() {
	s.T().Run("already initialized", func(t *testing.T) {
		statePath := fmt.Sprintf("%s/attestation.json", t.TempDir())
		_, err := os.Create(statePath)
		require.NoError(s.T(), err)
		// TODO: replace by a mock
		c, err := crafter.NewCrafter(testingStateManager(t, statePath), nil)
		require.NoError(s.T(), err)
		s.True(c.AlreadyInitialized(context.Background(), ""))
	})

	s.T().Run("non existing", func(t *testing.T) {
		statePath := fmt.Sprintf("%s/attestation.json", t.TempDir())
		c, err := crafter.NewCrafter(testingStateManager(t, statePath), nil)
		require.NoError(s.T(), err)
		s.False(c.AlreadyInitialized(context.Background(), ""))
	})
}

func (s *crafterSuite) SetupTest() {
	s.workflowMetadata = &v1.WorkflowMetadata{
		WorkflowId:     "workflow-id",
		Name:           "workflow-name",
		Project:        "project",
		Team:           "team",
		SchemaRevision: "1",
	}

	// we need to make sure that these env variables are not set
	// because these tests might be happening indeed inside a Github Action
	for k := range gitHubTestingEnvVars {
		s.T().Setenv(k, "")
	}

	s.T().Setenv("CI", "")

	s.repoPath = s.T().TempDir()
	repo, err := git.PlainInit(s.repoPath, false)
	require.NoError(s.T(), err)

	cfg, err := repo.Config()
	require.NoError(s.T(), err)
	cfg.Commit.GpgSign = config.NewOptBool(false)
	require.NoError(s.T(), repo.SetConfig(cfg))

	wt, err := repo.Worktree()
	require.NoError(s.T(), err)

	filename := filepath.Join(s.repoPath, "example-git-file")
	if err = os.WriteFile(filename, []byte("hello world!"), 0600); err != nil {
		require.NoError(s.T(), err)
	}

	_, err = wt.Add("example-git-file")
	require.NoError(s.T(), err)

	h, err := wt.Commit("test commit", &git.CommitOptions{
		Author: &object.Signature{
			Name:  "John Doe",
			Email: "john@doe.org",
			When:  time.Now(),
		},
	})
	require.NoError(s.T(), err)

	s.repoHead = h.String()
}

func TestSuite(t *testing.T) {
	suite.Run(t, new(crafterSuite))
}

func (s *crafterSuite) TestAddMaterialsAutomatic() {
	testCases := []struct {
		name           string
		materialPath   string
		materialName   string
		expectedType   schemaapi.CraftingSchema_Material_MaterialType
		uploadArtifact bool
		wantErr        bool
	}{
		{
			name:         "sarif",
			materialPath: "./materials/testdata/report.sarif",
			expectedType: schemaapi.CraftingSchema_Material_SARIF,
		},
		{
			name:         "openvex",
			materialPath: "./materials/testdata/openvex_v0.2.0.json",
			expectedType: schemaapi.CraftingSchema_Material_OPENVEX,
		},
		{
			name:         "HELM CHART",
			materialPath: "./materials/testdata/valid-chart.tgz",
			expectedType: schemaapi.CraftingSchema_Material_HELM_CHART,
		},
		{
			name:         "junit",
			materialPath: "./materials/testdata/junit.xml",
			expectedType: schemaapi.CraftingSchema_Material_JUNIT_XML,
		},
		{
			name:         "pitest",
			materialPath: "./materials/testdata/pitest.xml",
			expectedType: schemaapi.CraftingSchema_Material_PITEST_XML,
		},
		{
			name:         "junit with custom material name",
			materialName: "custom-junit-material",
			materialPath: "./materials/testdata/junit.xml",
			expectedType: schemaapi.CraftingSchema_Material_JUNIT_XML,
		},
		{
			// Detection must reach this kind rather than falling through to the
			// ARTIFACT catch-all, which would silently drop both the schema
			// validation and the annotations the kind exists to publish.
			name:         "chainloop AI security context",
			materialPath: "./materials/testdata/ai-security-context.json",
			expectedType: schemaapi.CraftingSchema_Material_CHAINLOOP_AI_SECURITY_CONTEXT,
		},
		{
			name:         "artifact",
			materialPath: "./materials/testdata/missing-empty.tgz",
			expectedType: schemaapi.CraftingSchema_Material_ARTIFACT,
		},
		{
			name:         "artifact - invalid junit",
			materialPath: "./materials/testdata/junit-invalid.xml",
			expectedType: schemaapi.CraftingSchema_Material_ARTIFACT,
		},
		{
			name:         "artifact - random file",
			materialPath: "./materials/testdata/random.json",
			expectedType: schemaapi.CraftingSchema_Material_ARTIFACT,
		},
		{
			name:           "random string",
			materialPath:   "random-string",
			expectedType:   schemaapi.CraftingSchema_Material_STRING,
			uploadArtifact: true,
		},
		{
			name:           "file too large",
			materialPath:   "./materials/testdata/sbom.cyclonedx.json",
			wantErr:        true,
			uploadArtifact: true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			var runner crafter.SupportedRunner = runners.NewGeneric()
			contract := "testdata/contracts/empty_generic.yaml"
			uploader := mUploader.NewUploader(s.T())

			if !tc.uploadArtifact {
				uploader.On("Upload", context.Background(), mock.Anything, mock.Anything, mock.Anything).
					Return(&casclient.UpDownStatus{
						Digest:   "deadbeef",
						Filename: "simple.txt",
					}, nil)
			}

			backend := &casclient.CASBackend{Uploader: uploader}

			// Establishing a maximum size for the artifact to be uploaded to the CAS causes an error
			// if the value is exceeded
			if tc.wantErr {
				backend.MaxSize = 1
			}

			c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, false, "", runner)
			require.NoError(s.T(), err)

			m, err := c.AddMaterialContactFreeWithAutoDetectedKind(context.Background(), "random-id", tc.materialName, tc.materialPath, backend, nil)
			if tc.wantErr {
				assert.ErrorIs(s.T(), err, materials.ErrBaseUploadAndCraft)
			} else {
				require.NoError(s.T(), err)
			}
			kind := m.GetMaterialType()
			assert.Equal(s.T(), tc.expectedType.String(), kind.String())
			if tc.materialName != "" {
				attestationMaterials := c.CraftingState.Attestation.Materials
				_, found := attestationMaterials[tc.materialName]
				assert.True(s.T(), found)
			}
		})
	}
}

func (s *crafterSuite) TestAddMaterialsAutomaticInvalidNameSurfacesValidationError() {
	var runner crafter.SupportedRunner = runners.NewGeneric()
	uploader := mUploader.NewUploader(s.T())

	c, err := newInitializedCrafter(s.T(), "testdata/contracts/empty_generic.yaml", &v1.WorkflowMetadata{}, false, "", runner)
	require.NoError(s.T(), err)

	m, err := c.AddMaterialContactFreeWithAutoDetectedKind(context.Background(), "random-id", "invalid_name", "./materials/testdata/junit.xml", &casclient.CASBackend{Uploader: uploader}, nil)
	require.Error(s.T(), err)
	assert.Nil(s.T(), m)
	assert.Contains(s.T(), err.Error(), "must contain only lowercase letters, numbers, and hyphens")
	assert.NotContains(s.T(), err.Error(), "failed to auto-discover material kind")
}

// TestAddMaterialRedactedSessionIsWhatPoliciesSee is the end-to-end guarantee,
// and the case that was impossible before: with a real (non-inline) CAS backend
// the sanitized copy is streamed away and dropped, so the only content left on
// the machine is the un-redacted file. Policies used to be evaluated against
// exactly that.
//
// The attached policy looks for the raw credential rather than the placeholder,
// so it can only stay quiet if the engine genuinely never receives it.
func (s *crafterSuite) TestAddMaterialRedactedSessionIsWhatPoliciesSee() {
	// Assembled from fragments so that nothing credential-shaped is committed,
	// matching the fixture placeholders in the aicodingsession package.
	const githubPAT = "ghp_erOZlZv0B1e3amrQ" + "ugdwZ8Ro2W4kDql9WPTf"

	sessionPath := materializeSessionFixture(s.T(),
		"./materials/aicodingsession/testdata/session-with-secrets.json")

	uploader := mUploader.NewUploader(s.T())
	uploader.On("Upload", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(&casclient.UpDownStatus{Digest: "deadbeef", Filename: "session-with-secrets.json"}, nil)
	backend := &casclient.CASBackend{Uploader: uploader}

	c, err := newInitializedCrafter(s.T(), "testdata/contracts/with_ai_session_policy.yaml",
		&v1.WorkflowMetadata{}, false, "", runners.NewGeneric())
	require.NoError(s.T(), err)

	m, err := c.AddMaterialContractFree(context.Background(), "",
		schemaapi.CraftingSchema_Material_CHAINLOOP_AI_CODING_SESSION.String(),
		"ai-session", sessionPath, backend, nil)
	require.NoError(s.T(), err)

	// The material is not inline, so the sanitized bytes live nowhere the
	// evaluation could have read them back from.
	assert.False(s.T(), m.InlineCas)
	assert.Equal(s.T(), v1.AnnotationValueTrue, m.Annotations[v1.AnnotationMaterialRedacted])

	evaluations := c.CraftingState.Attestation.PolicyEvaluations
	require.Len(s.T(), evaluations, 1)

	messages := make([]string, 0, len(evaluations[0].Violations))
	for _, v := range evaluations[0].Violations {
		messages = append(messages, v.GetMessage())
	}

	assert.Contains(s.T(), messages, "secrets were found and redacted in the coding session")
	assert.NotContains(s.T(), messages, "GitHub token reached the policy engine",
		"the policy engine was handed the un-redacted session")

	// The source file is untouched, which is precisely why reading it would have
	// leaked: the material no longer describes it.
	onDisk, err := os.ReadFile(sessionPath)
	require.NoError(s.T(), err)
	assert.Contains(s.T(), string(onDisk), githubPAT)
}

// TestAddMaterialCleanSessionIsMarkedScanned covers a session the scan found
// nothing in. It is marked redacted, so that policies can tell it apart from a
// session that was never scanned, and that marker must not make evaluation fail
// closed: the crafter hands the scanned bytes to the policy engine.
func (s *crafterSuite) TestAddMaterialCleanSessionIsMarkedScanned() {
	sessionPath := materializeSessionFixture(s.T(), "./materials/testdata/ai-coding-session.json")
	onDisk, err := os.ReadFile(sessionPath)
	require.NoError(s.T(), err)

	uploader := mUploader.NewUploader(s.T())
	uploader.On("Upload", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(&casclient.UpDownStatus{Digest: "deadbeef", Filename: "ai-coding-session.json"}, nil)
	backend := &casclient.CASBackend{Uploader: uploader}

	c, err := newInitializedCrafter(s.T(), "testdata/contracts/with_ai_session_policy.yaml",
		&v1.WorkflowMetadata{}, false, "", runners.NewGeneric())
	require.NoError(s.T(), err)

	m, err := c.AddMaterialContractFree(context.Background(), "",
		schemaapi.CraftingSchema_Material_CHAINLOOP_AI_CODING_SESSION.String(),
		"ai-session", sessionPath, backend, nil)
	require.NoError(s.T(), err)

	assert.Equal(s.T(), v1.AnnotationValueTrue, m.Annotations[v1.AnnotationMaterialRedacted])
	assert.Equal(s.T(), "0", m.Annotations[v1.AnnotationMaterialRedactionCount])
	assert.Equal(s.T(), strconv.Itoa(redaction.RulesetVersion), m.Annotations[v1.AnnotationMaterialRedactionRuleset])
	assert.NotContains(s.T(), m.Annotations, v1.AnnotationMaterialRedactionSkipped)

	// Nothing was replaced, so the digest is still that of the source file.
	sum := sha256.Sum256(onDisk)
	assert.Equal(s.T(), "sha256:"+hex.EncodeToString(sum[:]), m.GetArtifact().GetDigest())

	evaluations := c.CraftingState.Attestation.PolicyEvaluations
	require.Len(s.T(), evaluations, 1)
	assert.Empty(s.T(), evaluations[0].Violations)
}

// materializeSessionFixture writes a copy of an AI coding session fixture with
// its credential placeholders resolved, and returns its path. The crafter reads
// the artifact from disk, so the substitution has to land in a real file.
func materializeSessionFixture(t *testing.T, src string) string {
	t.Helper()

	content, err := os.ReadFile(src)
	require.NoError(t, err)

	// Keep in sync with fixtureSecrets in the aicodingsession package.
	secrets := map[string]string{
		"__AWS_ACCESS_KEY_ID__":     "AKIA" + "4G7TI63VCBIRS4GW",
		"__AWS_SECRET_ACCESS_KEY__": "kQ7zXn2VbW9pLm4RtY6" + "uHs3JdF8gA1cE5oPzQwXn",
		"__GITHUB_PAT__":            "ghp_erOZlZv0B1e3amrQ" + "ugdwZ8Ro2W4kDql9WPTf",
		"__ANTHROPIC_API_KEY__":     "sk-ant-api03-sT5wsx9DwmaHZDL0dUWKNhAhULxa35sUzyLFK9" + "5QBTZMDJTYn8p0J7ZQbwpYGYCQeW5eXAAGtVSmhp7UO9vxHJtSBC0xpAA",
		"__GIT_REPOSITORY_WITH_CREDENTIALS__": "https://oauth2:" +
			"ghp_erOZlZv0B1e3amrQ" + "ugdwZ8Ro2W4kDql9WPTf" + "@github.com/example/repo.git",
	}
	resolved := string(content)
	for placeholder, secret := range secrets {
		resolved = strings.ReplaceAll(resolved, placeholder, secret)
	}

	path := filepath.Join(t.TempDir(), filepath.Base(src))
	require.NoError(t, os.WriteFile(path, []byte(resolved), 0o600))
	return path
}

func (s *crafterSuite) TestAddMaterialsFromArchiveAtomic() {
	// Build the fixture in-process so no binary blob is checked in.
	zipFixture := filepath.Join(s.T().TempDir(), "two-files.zip")
	buildZip(s.T(), zipFixture, map[string]string{"alpha.txt": "alpha", "beta.txt": "beta"})

	s.Run("happy path: two files produce two materials", func() {
		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), "testdata/contracts/empty_generic.yaml", &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		// Nil uploader causes inline storage — no network required.
		backend := &casclient.CASBackend{}

		mts, err := c.AddMaterialsFromArchive(
			context.Background(),
			"",
			"ARTIFACT",
			"entry",
			zipFixture,
			materials.ArchiveZip,
			backend,
			nil,
			materials.DefaultArchiveLimits(),
		)

		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 2)

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Len(s.T(), stateMap, 2)

		// The first entry (in sorted path order) takes the exact --name; the
		// rest get stable positional suffixes. alpha.txt sorts before beta.txt.
		m1, has1 := stateMap["entry"]
		m2, has2 := stateMap["entry-1"]
		assert.True(s.T(), has1, "expected material entry in state")
		assert.True(s.T(), has2, "expected material entry-1 in state")

		// The recorded artifact filename must preserve each original entry
		// basename, not the derived material key. Deterministic sorted order:
		// entry -> alpha.txt, entry-1 -> beta.txt.
		assert.Equal(s.T(), "alpha.txt", m1.GetArtifact().GetName())
		assert.Equal(s.T(), "beta.txt", m2.GetArtifact().GetName())
	})

	s.Run("atomicity: over-tight limit leaves state empty", func() {
		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), "testdata/contracts/empty_generic.yaml", &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		backend := &casclient.CASBackend{}

		// MaxEntries:1 causes ErrTooManyEntries after the second entry.
		tightLimits := materials.ArchiveLimits{MaxEntries: 1, MaxTotalSize: 1 << 30}

		_, err = c.AddMaterialsFromArchive(
			context.Background(),
			"",
			"ARTIFACT",
			"entry",
			zipFixture,
			materials.ArchiveZip,
			backend,
			nil,
			tightLimits,
		)

		require.Error(s.T(), err)
		assert.ErrorIs(s.T(), err, materials.ErrTooManyEntries)

		// Atomicity: no materials must have been committed.
		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Empty(s.T(), stateMap, "state must be empty after a failed archive expansion")

		// Atomicity: policy evaluations must also be rolled back.
		assert.Empty(s.T(), c.CraftingState.GetAttestation().GetPolicyEvaluations(), "policy evaluations must be rolled back after a failed archive expansion")
	})
}

// buildZip creates a zip archive at the given path containing the provided
// files (entry name → content). All entries are regular files.
func buildZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
}

// buildTarGz creates a .tar.gz archive at path containing regular files,
// directory entries, and symlinks as described by the parameters.
func buildTarGz(t *testing.T, path string, regular map[string]string, dirs []string, symlinks map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)

	for name, content := range regular {
		hdr := &tar.Header{
			Name:     name,
			Typeflag: tar.TypeReg,
			Mode:     0o600,
			Size:     int64(len(content)),
		}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err = tw.Write([]byte(content))
		require.NoError(t, err)
	}
	for _, name := range dirs {
		hdr := &tar.Header{
			Name:     name,
			Typeflag: tar.TypeDir,
			Mode:     0o700,
		}
		require.NoError(t, tw.WriteHeader(hdr))
	}
	for name, target := range symlinks {
		hdr := &tar.Header{
			Name:     name,
			Typeflag: tar.TypeSymlink,
			Linkname: target,
		}
		require.NoError(t, tw.WriteHeader(hdr))
	}

	require.NoError(t, tw.Close())
	require.NoError(t, gw.Close())
}

// buildTar creates an uncompressed .tar archive of regular files.
func buildTar(t *testing.T, path string, regular map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	tw := tar.NewWriter(f)
	for name, content := range regular {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(content))}))
		_, err = tw.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
}

func (s *crafterSuite) TestAddMaterialsFromArchiveBehavior() {
	const contract = "testdata/contracts/empty_generic.yaml"
	backend := &casclient.CASBackend{}

	s.Run("name collision: both names present with suffix", func() {
		dir := s.T().TempDir()
		p := filepath.Join(dir, "collide.zip")
		buildZip(s.T(), p, map[string]string{
			"scan.json":        `{"a":1}`,
			"nested/scan.json": `{"b":2}`,
		})

		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(
			context.Background(),
			"", "ARTIFACT", "", p,
			materials.ArchiveZip, backend, nil,
			materials.DefaultArchiveLimits(),
		)
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 2)

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Len(s.T(), stateMap, 2)
		// Entries sharing a basename still get distinct names: no --name given,
		// so the first sorted entry is "material" and the next "material-1".
		_, hasMat := stateMap["material"]
		_, hasMat1 := stateMap["material-1"]
		assert.True(s.T(), hasMat, "expected material material in state")
		assert.True(s.T(), hasMat1, "expected material material-1 in state")
	})

	s.Run("name: first entry takes the exact --name", func() {
		dir := s.T().TempDir()
		p := filepath.Join(dir, "prefix.zip")
		buildZip(s.T(), p, map[string]string{
			"a.json": `{"x":1}`,
		})

		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(
			context.Background(),
			"", "ARTIFACT", "sboms", p,
			materials.ArchiveZip, backend, nil,
			materials.DefaultArchiveLimits(),
		)
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 1)

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Len(s.T(), stateMap, 1)
		_, found := stateMap["sboms"]
		assert.True(s.T(), found, "expected material sboms in state")
	})

	s.Run("skip dirs and symlinks in tar.gz: only regular file becomes material", func() {
		dir := s.T().TempDir()
		p := filepath.Join(dir, "mixed.tar.gz")
		buildTarGz(s.T(), p,
			map[string]string{"real.txt": "hello"},
			[]string{"adir/"},
			map[string]string{"link.txt": "real.txt"},
		)

		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(
			context.Background(),
			"", "ARTIFACT", "", p,
			materials.ArchiveTarGz, backend, nil,
			materials.DefaultArchiveLimits(),
		)
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 1, "only the regular file must become a material")

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Len(s.T(), stateMap, 1)
		realMat, hasReal := stateMap["material"]
		assert.True(s.T(), hasReal, "expected material material in state")
		// The original filename is still preserved in the artifact metadata.
		assert.Equal(s.T(), "real.txt", realMat.GetArtifact().GetName())
	})

	s.Run("traversal rejection: ../escape.txt entry causes error and empty state", func() {
		dir := s.T().TempDir()
		p := filepath.Join(dir, "evil.tar.gz")
		buildTarGz(s.T(), p,
			map[string]string{"../escape.txt": "evil"},
			nil, nil,
		)

		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		_, err = c.AddMaterialsFromArchive(
			context.Background(),
			"", "ARTIFACT", "", p,
			materials.ArchiveTarGz, backend, nil,
			materials.DefaultArchiveLimits(),
		)
		require.Error(s.T(), err, "path-traversal entry must cause an error")
		assert.ErrorIs(s.T(), err, materials.ErrUnsafeEntry)

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Empty(s.T(), stateMap, "state must be empty after traversal rejection (atomic rollback)")
	})

	s.Run("tar.gz happy path: two regular files produce two materials", func() {
		dir := s.T().TempDir()
		p := filepath.Join(dir, "two.tar.gz")
		buildTarGz(s.T(), p,
			map[string]string{
				"alpha.txt": "aaa",
				"beta.txt":  "bbb",
			},
			nil, nil,
		)

		runner := runners.NewGeneric()
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(
			context.Background(),
			"", "ARTIFACT", "", p,
			materials.ArchiveTarGz, backend, nil,
			materials.DefaultArchiveLimits(),
		)
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 2)

		stateMap := c.CraftingState.GetAttestation().GetMaterials()
		assert.Len(s.T(), stateMap, 2)
		m1, has1 := stateMap["material"]
		m2, has2 := stateMap["material-1"]
		assert.True(s.T(), has1, "expected material material in state")
		assert.True(s.T(), has2, "expected material material-1 in state")
		// Deterministic sorted order: material -> alpha.txt, material-1 -> beta.txt.
		assert.Equal(s.T(), "alpha.txt", m1.GetArtifact().GetName())
		assert.Equal(s.T(), "beta.txt", m2.GetArtifact().GetName())
	})

	s.Run("reproducible: names map to entries by sorted path, independent of stored order", func() {
		// Build two archives with the same three files; map iteration in buildZip
		// stores them in arbitrary order, so this also exercises order-independence.
		dir := s.T().TempDir()
		p1 := filepath.Join(dir, "one.zip")
		p2 := filepath.Join(dir, "two.zip")
		files := map[string]string{"m.json": "1", "a.json": "2", "z.json": "3"}
		buildZip(s.T(), p1, files)
		buildZip(s.T(), p2, files)

		mapping := func(p string) map[string]string {
			runner := runners.NewGeneric()
			c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runner)
			require.NoError(s.T(), err)
			_, err = c.AddMaterialsFromArchive(
				context.Background(),
				"", "ARTIFACT", "scan", p,
				materials.ArchiveZip, backend, nil,
				materials.DefaultArchiveLimits(),
			)
			require.NoError(s.T(), err)
			out := map[string]string{}
			for k, m := range c.CraftingState.GetAttestation().GetMaterials() {
				out[k] = m.GetArtifact().GetName()
			}
			return out
		}

		// Sorted paths a.json < m.json < z.json → scan, scan-1, scan-2.
		want := map[string]string{"scan": "a.json", "scan-1": "m.json", "scan-2": "z.json"}
		assert.Equal(s.T(), want, mapping(p1))
		assert.Equal(s.T(), want, mapping(p2), "same content must yield an identical name→file mapping")
	})
}

// TestAddMaterialsFromArchiveCombinations battle-tests the explode path across
// archive formats, naming scenarios, and failure/rollback paths.
func (s *crafterSuite) TestAddMaterialsFromArchiveCombinations() {
	const contract = "testdata/contracts/empty_generic.yaml"
	backend := &casclient.CASBackend{}

	// keys returns the sorted material names currently in the crafting state.
	keys := func(c *testingCrafter) []string {
		return slices.Sorted(maps.Keys(c.CraftingState.GetAttestation().GetMaterials()))
	}

	s.Run("uncompressed tar explodes named-first in sorted order", func() {
		p := filepath.Join(s.T().TempDir(), "u.tar")
		buildTar(s.T(), p, map[string]string{"b.txt": "b", "a.txt": "a"})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p, materials.ArchiveTar, backend, nil, materials.DefaultArchiveLimits())
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 2)
		state := c.CraftingState.GetAttestation().GetMaterials()
		assert.Equal(s.T(), []string{"scan", "scan-1"}, keys(c))
		// a.txt sorts first → exact name; b.txt → scan-1.
		assert.Equal(s.T(), "a.txt", state["scan"].GetArtifact().GetName())
		assert.Equal(s.T(), "b.txt", state["scan-1"].GetArtifact().GetName())
	})

	s.Run("named with multiple entries: name, name-1, name-2", func() {
		p := filepath.Join(s.T().TempDir(), "multi.zip")
		buildZip(s.T(), p, map[string]string{"c.json": "3", "a.json": "1", "b.json": "2"})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		mts, err := c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p, materials.ArchiveZip, backend, nil, materials.DefaultArchiveLimits())
		require.NoError(s.T(), err)
		assert.Len(s.T(), mts, 3)
		assert.Equal(s.T(), []string{"scan", "scan-1", "scan-2"}, keys(c))
	})

	s.Run("name collides with an existing material: derived names start at -1", func() {
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		p1 := filepath.Join(s.T().TempDir(), "first.zip")
		buildZip(s.T(), p1, map[string]string{"x.txt": "x"})
		_, err = c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p1, materials.ArchiveZip, backend, nil, materials.DefaultArchiveLimits())
		require.NoError(s.T(), err)

		// Re-adding under the same --name must not overwrite "scan"; the new
		// entry is allocated the next free suffix.
		p2 := filepath.Join(s.T().TempDir(), "second.zip")
		buildZip(s.T(), p2, map[string]string{"y.txt": "y"})
		_, err = c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p2, materials.ArchiveZip, backend, nil, materials.DefaultArchiveLimits())
		require.NoError(s.T(), err)

		assert.Equal(s.T(), []string{"scan", "scan-1"}, keys(c))
	})

	s.Run("max total size exceeded rolls back to empty", func() {
		p := filepath.Join(s.T().TempDir(), "big.zip")
		buildZip(s.T(), p, map[string]string{"a.txt": "0123456789", "b.txt": "0123456789"})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		tight := materials.ArchiveLimits{MaxEntries: 10000, MaxTotalSize: 4}
		_, err = c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p, materials.ArchiveZip, backend, nil, tight)
		require.Error(s.T(), err)
		assert.ErrorIs(s.T(), err, materials.ErrArchiveTooLarge)
		assert.Empty(s.T(), c.CraftingState.GetAttestation().GetMaterials())
	})

	s.Run("invalid entry mid-stage rolls back the already-staged entry", func() {
		p := filepath.Join(s.T().TempDir(), "mixed-sarif.zip")
		buildZip(s.T(), p, map[string]string{
			// a-valid sorts before b-invalid, so the valid entry stages first and
			// must be rolled back when the invalid one fails.
			"a-valid.sarif":   `{"$schema":"https://json.schemastore.org/sarif-2.1.0.json","version":"2.1.0","runs":[{"tool":{"driver":{"name":"t"}},"results":[]}]}`,
			"b-invalid.sarif": `{"hello":"world"}`,
		})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		_, err = c.AddMaterialsFromArchive(context.Background(), "", "SARIF", "scan", p, materials.ArchiveZip, backend, nil, materials.DefaultArchiveLimits())
		require.Error(s.T(), err)
		assert.Empty(s.T(), c.CraftingState.GetAttestation().GetMaterials(), "a staging failure must roll back every entry")
		assert.Empty(s.T(), c.CraftingState.GetAttestation().GetPolicyEvaluations())
	})

	s.Run("archive with no regular files errors and stages nothing", func() {
		p := filepath.Join(s.T().TempDir(), "empty.tar.gz")
		// Only a directory entry and a symlink — both skipped by the walker.
		buildTarGz(s.T(), p, map[string]string{}, []string{"adir/"}, map[string]string{"link": "adir"})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		_, err = c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p, materials.ArchiveTarGz, backend, nil, materials.DefaultArchiveLimits())
		require.Error(s.T(), err)
		assert.ErrorContains(s.T(), err, "no processable entries")
		assert.Empty(s.T(), c.CraftingState.GetAttestation().GetMaterials())
	})

	s.Run("user annotations propagate to every exploded material", func() {
		p := filepath.Join(s.T().TempDir(), "annotated.zip")
		buildZip(s.T(), p, map[string]string{"a.txt": "a", "b.txt": "b"})
		c, err := newInitializedCrafter(s.T(), contract, &v1.WorkflowMetadata{}, true, "", runners.NewGeneric())
		require.NoError(s.T(), err)

		annotations := map[string]string{"environment": "ci"}
		mts, err := c.AddMaterialsFromArchive(context.Background(), "", "ARTIFACT", "scan", p, materials.ArchiveZip, backend, annotations, materials.DefaultArchiveLimits())
		require.NoError(s.T(), err)
		require.Len(s.T(), mts, 2)
		for _, mt := range mts {
			assert.Equal(s.T(), "ci", mt.GetAnnotations()["environment"], "annotation must be attached to every exploded material")
		}
	})
}

func loadSchema(path string) (*schemaapi.CraftingSchema, error) {
	// Extract json formatted data
	content, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}

	jsonSchemaRaw, err := unmarshal.LoadJSONBytes(content, filepath.Ext(path))
	if err != nil {
		return nil, err
	}

	schema := &schemaapi.CraftingSchema{}
	if err := protojson.Unmarshal(jsonSchemaRaw, schema); err != nil {
		return nil, err
	}

	return schema, nil
}

func loadSchemaV2(path string) (*schemaapi.CraftingSchemaV2, error) {
	content, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}

	jsonSchemaRaw, err := unmarshal.LoadJSONBytes(content, filepath.Ext(path))
	if err != nil {
		return nil, err
	}

	schema := &schemaapi.CraftingSchemaV2{}
	if err := protojson.Unmarshal(jsonSchemaRaw, schema); err != nil {
		return nil, err
	}

	return schema, nil
}

func (s *crafterSuite) TestAddMaterialDuplicateName() {
	const (
		contractFree  = "contract-free"
		fromContract  = "from-contract"
		autoDetected  = "auto-detected"
		duplicateName = "non-functional-test"
	)

	testCases := []struct {
		name     string
		contract string
		// method selects the crafter add method to use
		method       string
		materialName string
		replace      bool
		wantErr      bool
	}{
		{
			name:         "contract free, duplicate name fails",
			contract:     "testdata/contracts/empty_generic.yaml",
			method:       contractFree,
			materialName: duplicateName,
			wantErr:      true,
		},
		{
			name:         "contract free, duplicate name with replace overwrites",
			contract:     "testdata/contracts/empty_generic.yaml",
			method:       contractFree,
			materialName: duplicateName,
			replace:      true,
		},
		{
			name:         "auto detected, duplicate name fails",
			contract:     "testdata/contracts/empty_generic.yaml",
			method:       autoDetected,
			materialName: duplicateName,
			wantErr:      true,
		},
		{
			name:         "auto detected, duplicate name with replace overwrites",
			contract:     "testdata/contracts/empty_generic.yaml",
			method:       autoDetected,
			materialName: duplicateName,
			replace:      true,
		},
		{
			name:         "from contract, duplicate name fails",
			contract:     "testdata/contracts/with_material_annotations.yaml",
			method:       fromContract,
			materialName: "string",
			wantErr:      true,
		},
		{
			name:         "from contract, duplicate name with replace overwrites",
			contract:     "testdata/contracts/with_material_annotations.yaml",
			method:       fromContract,
			materialName: "string",
			replace:      true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			ctx := context.Background()
			// STRING materials are stored inline, so nothing is uploaded
			backend := &casclient.CASBackend{Uploader: mUploader.NewUploader(s.T())}

			c, err := newInitializedCrafter(s.T(), tc.contract, &v1.WorkflowMetadata{}, false, "", runners.NewGeneric())
			require.NoError(s.T(), err)

			add := func(value string, opts ...crafter.AddOpt) (*v1.Attestation_Material, error) {
				switch tc.method {
				case fromContract:
					return c.AddMaterialFromContract(ctx, "", tc.materialName, value, backend, nil, opts...)
				case autoDetected:
					return c.AddMaterialContactFreeWithAutoDetectedKind(ctx, "", tc.materialName, value, backend, nil, opts...)
				default:
					return c.AddMaterialContractFree(ctx, "", schemaapi.CraftingSchema_Material_STRING.String(), tc.materialName, value, backend, nil, opts...)
				}
			}

			_, err = add("first-value")
			require.NoError(s.T(), err)

			// Capture the logs of the second add only
			var logs bytes.Buffer
			logger := zerolog.New(&logs)
			c.Logger = &logger

			_, err = add("second-value", crafter.WithReplace(tc.replace))

			// The replace line is logged once, only when the material is replaced,
			// not once per kind probed by the auto-detection.
			wantReplaceLogs := 0
			if tc.replace {
				wantReplaceLogs = 1
			}
			assert.Equal(s.T(), wantReplaceLogs, strings.Count(logs.String(), "material already set, replacing it"))

			got := c.CraftingState.Attestation.Materials[tc.materialName]
			require.NotNil(s.T(), got)

			if tc.wantErr {
				require.Error(s.T(), err)
				assert.ErrorIs(s.T(), err, crafter.ErrMaterialAlreadyExists)
				assert.Contains(s.T(), err.Error(), tc.materialName)
				// the first material is kept
				assert.Equal(s.T(), "first-value", got.GetString_().GetValue())
				return
			}

			require.NoError(s.T(), err)
			assert.Equal(s.T(), "second-value", got.GetString_().GetValue())
		})
	}
}
