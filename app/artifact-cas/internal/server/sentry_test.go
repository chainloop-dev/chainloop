//
// Copyright 2026 The Chainloop Authors.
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

package server

import (
	"context"
	"testing"

	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/getsentry/sentry-go"
	jwtMiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
	"github.com/stretchr/testify/assert"
)

func TestConfigureSentryScope(t *testing.T) {
	testCases := []struct {
		name     string
		claims   *casJWT.Claims
		wantTags map[string]string
	}{
		{
			name:     "request with the org in its claims",
			claims:   &casJWT.Claims{StoredSecretID: "secret-id", BackendType: "OCI", OrgID: "org-a"},
			wantTags: map[string]string{"org.id": "org-a"},
		},
		{
			name:     "request without an org in its claims",
			claims:   &casJWT.Claims{StoredSecretID: "secret-id", BackendType: "OCI"},
			wantTags: map[string]string{},
		},
		{
			name:     "request without authentication",
			wantTags: map[string]string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.claims != nil {
				ctx = jwtMiddleware.NewContext(ctx, tc.claims)
			}

			scope := sentry.NewScope()
			configureSentryScope(ctx, scope, "request")

			event := scope.ApplyToEvent(sentry.NewEvent(), nil, nil)
			assert.Equal(t, tc.wantTags, event.Tags)
			assert.Contains(t, event.Contexts, "Request")
		})
	}
}
