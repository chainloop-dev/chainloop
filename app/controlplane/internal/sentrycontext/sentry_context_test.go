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

package sentrycontext

import (
	"context"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	sentryhub "github.com/chainloop-dev/chainloop/pkg/sentrycontext"

	"github.com/getsentry/sentry-go"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSentryContext(t *testing.T) {
	handler := func(_ context.Context, _ any) (any, error) {
		return "response", nil
	}

	middleware := NewSentryContext()
	_, err := middleware(handler)(context.Background(), "request")
	assert.NoError(t, err)
}

// scopeTags returns the tags that the scope of the hub in ctx adds to an event
func scopeTags(ctx context.Context) map[string]string {
	hub := sentry.GetHubFromContext(ctx)
	if hub == nil {
		return nil
	}

	return hub.Scope().ApplyToEvent(sentry.NewEvent(), nil, nil).Tags
}

func TestNewSentryContextOrgTags(t *testing.T) {
	org := &entities.Org{ID: "org-id", Name: "my-org"}
	orgTags := map[string]string{sentryhub.TagOrgID: "org-id", sentryhub.TagOrgName: "my-org"}

	testCases := []struct {
		name        string
		middlewares []middleware.Middleware
		org         *entities.Org
		wantTags    map[string]string
	}{
		{
			name:        "request with an org",
			middlewares: []middleware.Middleware{sentryhub.NewSentryHub(), NewSentryContext()},
			org:         org,
			wantTags:    orgTags,
		},
		{
			name:        "request without an org",
			middlewares: []middleware.Middleware{sentryhub.NewSentryHub(), NewSentryContext()},
			wantTags:    map[string]string{},
		},
		{
			name:        "request without a hub from NewSentryHub",
			middlewares: []middleware.Middleware{NewSentryContext()},
			org:         org,
			wantTags:    orgTags,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.org != nil {
				ctx = entities.WithCurrentOrg(ctx, tc.org)
			}

			var gotTags map[string]string
			handler := func(ctx context.Context, _ any) (any, error) {
				gotTags = scopeTags(ctx)
				return nil, nil
			}

			_, err := middleware.Chain(tc.middlewares...)(handler)(ctx, "request")
			require.NoError(t, err)
			assert.Equal(t, tc.wantTags, gotTags)
			assert.Empty(t, scopeTags(sentry.SetHubOnContext(context.Background(), sentry.CurrentHub())), "the global scope must not change")
		})
	}
}

// Two requests of different orgs overlap: the first one is still running when the second one
// sets its scope. Each request must keep the tags of its own org.
func TestNewSentryContextConcurrentRequests(t *testing.T) {
	chain := middleware.Chain(sentryhub.NewSentryHub(), NewSentryContext())
	orgA := &entities.Org{ID: "org-a", Name: "org-a-name"}
	orgB := &entities.Org{ID: "org-b", Name: "org-b-name"}

	started, resume := make(chan struct{}), make(chan struct{})
	tagsA := make(chan map[string]string, 1)
	errA := make(chan error, 1)
	go func() {
		_, err := chain(func(ctx context.Context, _ any) (any, error) {
			close(started)
			<-resume
			tagsA <- scopeTags(ctx)
			return nil, nil
		})(entities.WithCurrentOrg(context.Background(), orgA), "request-a")
		errA <- err
	}()

	<-started
	var tagsB map[string]string
	_, err := chain(func(ctx context.Context, _ any) (any, error) {
		tagsB = scopeTags(ctx)
		return nil, nil
	})(entities.WithCurrentOrg(context.Background(), orgB), "request-b")
	require.NoError(t, err)
	close(resume)
	require.NoError(t, <-errA)

	assert.Equal(t, map[string]string{sentryhub.TagOrgID: "org-a", sentryhub.TagOrgName: "org-a-name"}, <-tagsA)
	assert.Equal(t, map[string]string{sentryhub.TagOrgID: "org-b", sentryhub.TagOrgName: "org-b-name"}, tagsB)
}

func TestBuildAuthContext(t *testing.T) {
	org := &entities.Org{ID: "org1", Name: "OrgName"}
	user := &entities.User{ID: "user1"}
	apiToken := &entities.APIToken{ID: "token1"}
	role := "admin"

	t.Run("with user and org", func(t *testing.T) {
		authContext := buildAuthContext(user, nil, org, role)
		assert.NotNil(t, authContext)
		assert.Equal(t, "user1", authContext["id"])
		assert.Equal(t, false, authContext["serviceAccount"])
		assert.Equal(t, "org1", authContext["orgID"])
		assert.Equal(t, "OrgName", authContext["orgName"])
		assert.Equal(t, "admin", authContext["role"])
	})

	t.Run("with apiToken and org", func(t *testing.T) {
		authContext := buildAuthContext(nil, apiToken, org, role)
		assert.NotNil(t, authContext)
		assert.Equal(t, "token1", authContext["id"])
		assert.Equal(t, true, authContext["serviceAccount"])
		assert.Equal(t, "org1", authContext["orgID"])
		assert.Equal(t, "OrgName", authContext["orgName"])
		assert.Equal(t, "admin", authContext["role"])
	})

	t.Run("with nil org", func(t *testing.T) {
		authContext := buildAuthContext(user, nil, nil, role)
		assert.Nil(t, authContext)
	})

	t.Run("with nil user and apiToken", func(t *testing.T) {
		authContext := buildAuthContext(nil, nil, org, role)
		assert.NotNil(t, authContext)
	})
}
