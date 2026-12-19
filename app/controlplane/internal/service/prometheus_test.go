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

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	bizMocks "github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/mocks"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/jwt/apitoken"
	jwtmiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// The metrics endpoint resolves the organization from the token row by ID. After a rename, another
// organization can take the old name, so the org_name claim of an old token must not select it.
func TestPrometheusServeHTTPResolvesOrganizationByID(t *testing.T) {
	orgID := uuid.New()
	tokenID := uuid.New()
	orgScope := authz.ResourceTypeOrganization
	revokedAt := time.Now()
	const oldName, newName = "acme", "acme2"

	// The token was minted when the organization was "acme". It is now "acme2", and a new
	// organization uses "acme", which has a Prometheus integration.
	claims := &apitoken.CustomClaims{OrgID: orgID.String(), OrgName: oldName}
	claims.ID = tokenID.String()

	row := func() *biz.APIToken {
		return &biz.APIToken{ID: tokenID, OrganizationID: orgID, Scope: &orgScope, ScopeID: &orgID}
	}

	revoked := row()
	revoked.RevokedAt = &revokedAt
	otherOrg := row()
	otherID := uuid.New()
	otherOrg.OrganizationID, otherOrg.ScopeID = otherID, &otherID

	testCases := []struct {
		name     string
		urlOrg   string
		token    *biz.APIToken
		tokenErr error
		wantCode int
	}{
		{name: "old name of a renamed organization", urlOrg: oldName, token: row(), wantCode: http.StatusForbidden},
		{name: "current name passes the token check", urlOrg: newName, token: row(), wantCode: http.StatusNotFound},
		{name: "revoked token", urlOrg: newName, token: revoked, wantCode: http.StatusUnauthorized},
		{name: "unknown token", urlOrg: newName, tokenErr: biz.NewErrNotFound("token"), wantCode: http.StatusUnauthorized},
		{name: "row of another organization", urlOrg: newName, token: otherOrg, wantCode: http.StatusUnauthorized},
		{name: "database error", urlOrg: newName, tokenErr: errors.New("connection refused"), wantCode: http.StatusInternalServerError},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tokenRepo := bizMocks.NewAPITokenRepo(t)
			tokenRepo.On("FindByID", mock.Anything, tokenID).Return(tc.token, tc.tokenErr)
			tokenUC, err := biz.NewAPITokenUseCase(tokenRepo, &biz.APITokenJWTConfig{SymmetricHmacKey: "test"}, nil, nil, nil, nil)
			require.NoError(t, err)

			orgRepo := bizMocks.NewOrganizationRepo(t)
			orgRepo.On("FindByID", mock.Anything, orgID).Return(&biz.Organization{ID: orgID.String(), Name: newName}, nil).Maybe()
			orgUC := biz.NewOrganizationUseCase(orgRepo, nil, nil, nil, nil, nil, nil)

			promUC := biz.NewPrometheusUseCase([]*conf.PrometheusIntegrationSpec{{OrgName: oldName}}, orgUC, nil, nil)
			svc := NewPrometheusService(orgUC, promUC, tokenUC)

			req := httptest.NewRequest(http.MethodGet, "/prom/"+tc.urlOrg+"/metrics", nil)
			req = req.WithContext(jwtmiddleware.NewContext(context.Background(), claims))
			req = mux.SetURLVars(req, map[string]string{"org_name": tc.urlOrg})
			rec := httptest.NewRecorder()

			svc.ServeHTTP(rec, req)
			assert.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
		})
	}
}
