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

package testhelpers

import (
	"context"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	config "github.com/chainloop-dev/chainloop/app/controlplane/pkg/conf/controlplane/config/v1"
	// Required for the database waitFor strategy
	_ "github.com/lib/pq"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/data"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/policies"
	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	robotaccount "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	backends "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	backendsm "github.com/chainloop-dev/chainloop/pkg/blobmanager/mocks"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	testcontainers "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// TestingUseCases holds all the test data that can be used in the different suites
// NOTE: It connects to a real database
type TestingUseCases struct {
	// Misc
	DB   *TestDatabase
	Data *data.Data
	L    log.Logger

	// Use cases
	Membership             *biz.MembershipUseCase
	CASBackend             *biz.CASBackendUseCase
	Integration            *biz.IntegrationUseCase
	Organization           *biz.OrganizationUseCase
	WorkflowContract       *biz.WorkflowContractUseCase
	Workflow               *biz.WorkflowUseCase
	WorkflowRun            *biz.WorkflowRunUseCase
	WorkflowRunEvent       *biz.WorkflowRunEventUseCase
	Prometheus             *biz.PrometheusUseCase
	User                   *biz.UserUseCase
	RobotAccount           *biz.RobotAccountUseCase
	RegisteredIntegrations sdk.AvailablePlugins
	CASMapping             *biz.CASMappingUseCase
	OrgInvitation          *biz.OrgInvitationUseCase
	Referrer               *biz.ReferrerUseCase
	APIToken               *biz.APITokenUseCase
	Enforcer               *authz.CasbinEnforcer
	AttestationState       *biz.AttestationStateUseCase
	ProjectVersion         *biz.ProjectVersionUseCase
	Project                *biz.ProjectUseCase
	OrgMetrics             *biz.OrgMetricsUseCase
	Group                  *biz.GroupUseCase
	LoginHandoff           *biz.LoginHandoffUseCase
	// Repositories that can be used for custom crafting of use-cases
	Repos *TestingRepos
}

type TestingRepos struct {
	Membership        biz.MembershipRepo
	Referrer          biz.ReferrerRepo
	Workflow          biz.WorkflowRepo
	WorkflowRunRepo   biz.WorkflowRunRepo
	WorkflowRunEvent  biz.WorkflowRunEventRepo
	AttestationState  biz.AttestationStateRepo
	OrganizationRepo  biz.OrganizationRepo
	GroupRepo         biz.GroupRepo
	OrgInvitationRepo biz.OrgInvitationRepo
	APITokenRepo      biz.APITokenRepo
	LoginHandoffRepo  biz.LoginHandoffRepo
}

type newTestingOpts struct {
	credsReaderWriter       credentials.ReaderWriter
	integrations            sdk.AvailablePlugins
	providers               backends.Providers
	onboardingConfiguration []*config.OnboardingSpec
}

type NewTestingUCOpt func(*newTestingOpts)

func WithCredsReaderWriter(rw credentials.ReaderWriter) NewTestingUCOpt {
	return func(tu *newTestingOpts) {
		tu.credsReaderWriter = rw
	}
}

func WithRegisteredIntegration(i sdk.FanOut) NewTestingUCOpt {
	return func(tu *newTestingOpts) {
		if tu.integrations == nil {
			tu.integrations = []*sdk.FanOutP{{FanOut: i}}
		} else {
			tu.integrations = append(tu.integrations, &sdk.FanOutP{FanOut: i})
		}
	}
}

func WithOnboardingConfiguration(conf []*config.OnboardingSpec) NewTestingUCOpt {
	return func(tu *newTestingOpts) {
		tu.onboardingConfiguration = conf
	}
}

func WithBackendProviders(providers backends.Providers) NewTestingUCOpt {
	return func(tu *newTestingOpts) {
		tu.providers = providers
	}
}

func NewTestingUseCases(t *testing.T, opts ...NewTestingUCOpt) *TestingUseCases {
	// default args
	newArgs := &newTestingOpts{credsReaderWriter: creds.NewReaderWriter(t),
		integrations: make(sdk.AvailablePlugins, 0),
		providers: backends.Providers{
			"OCI": backendsm.NewProvider(t),
		},
	}

	// Overrides
	for _, opt := range opts {
		opt(newArgs)
	}

	db := NewTestDatabase(t)
	log := log.NewStdLogger(io.Discard)
	testData, _, err := WireTestData(t.Context(), db, t, log, newArgs.credsReaderWriter, &robotaccount.Builder{}, &conf.Auth{
		GeneratedJwsHmacSecret:        "test",
		CasRobotAccountPrivateKeyPath: "./testdata/test-key.ec.pem",
	}, &conf.Bootstrap{}, newArgs.onboardingConfiguration, newArgs.integrations, newArgs.providers)
	assert.NoError(t, err)

	// Run DB migrations for testing
	require.NoError(t, testData.Data.SchemaLoad())

	return testData
}

type TestDatabase struct {
	instance testcontainers.Container
}

func NewTestDatabase(t *testing.T) *TestDatabase {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	const port = "5432/tcp"
	dbURL := func(host string, port network.Port) string {
		return fmt.Sprintf("postgres://postgres:postgres@%s:%s/postgres?sslmode=disable", host, port.Port())
	}

	req := testcontainers.ContainerRequest{
		Image:        "postgres:16-alpine",
		ExposedPorts: []string{port},
		AutoRemove:   true,
		Env: map[string]string{
			"POSTGRES_USER":     "postgres",
			"POSTGRES_PASSWORD": "postgres",
			"POSTGRES_DB":       "controlplane_test",
		},
		// The database is disposable, so trade durability for speed.
		// Never use these settings outside of tests.
		Cmd: []string{
			"postgres",
			"-c", "fsync=off",
			"-c", "synchronous_commit=off",
			"-c", "full_page_writes=off",
		},
		Tmpfs:      map[string]string{"/var/lib/postgresql/data": "rw"},
		WaitingFor: wait.ForSQL(port, "postgres", dbURL).WithStartupTimeout(time.Second * 5),
	}

	postgres, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	require.NoError(t, err)
	return &TestDatabase{
		instance: postgres,
	}
}

func (db *TestDatabase) Port(t *testing.T) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := db.instance.MappedPort(ctx, "5432")
	require.NoError(t, err)
	return int(p.Num())
}

func (db *TestDatabase) ConnectionString(t *testing.T) string {
	return fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/postgres", db.Port(t))
}

func NewConfData(db *TestDatabase, t *testing.T) *conf.Data {
	return &conf.Data{
		Database: &conf.Data_Database{Driver: "pgx", Source: db.ConnectionString(t)},
	}
}

func NewCASBackendConfig() *conf.Bootstrap_CASServer {
	return &conf.Bootstrap_CASServer{
		DefaultEntryMaxSize: "100MB",
	}
}

func NewCASServerOptions(in *conf.Bootstrap_CASServer) *biz.CASServerDefaultOpts {
	return &biz.CASServerDefaultOpts{
		DefaultEntryMaxSize: in.GetDefaultEntryMaxSize(),
	}
}

func NewPromSpec() []*conf.PrometheusIntegrationSpec {
	return []*conf.PrometheusIntegrationSpec{}
}

func NewDataConfig(in *conf.Data) *config.DatabaseConfig {
	return &config.DatabaseConfig{
		Driver: in.Database.Driver,
		Source: in.Database.Source,
	}
}

func NewPolicyProviderConfig(in *conf.Bootstrap) []*policies.NewRegistryConfig {
	out := make([]*policies.NewRegistryConfig, 0, len(in.PolicyProviders))
	for _, p := range in.PolicyProviders {
		out = append(out, &policies.NewRegistryConfig{Name: p.Name, Host: p.Host, Default: p.Default})
	}
	return out
}

func (db *TestDatabase) Close(t *testing.T) {
	testcontainers.CleanupContainer(t, db.instance, testcontainers.StopTimeout(time.Minute))
}

// We use an env variable because testing flags will require us to add them to each testing package
func IntegrationTestsEnabled() bool {
	return os.Getenv("SKIP_INTEGRATION") != "true"
}
