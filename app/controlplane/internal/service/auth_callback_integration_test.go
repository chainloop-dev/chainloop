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

//nolint:goconst // Keep the claims and emails of the test cases readable.
package service

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	authenticator "github.com/chainloop-dev/chainloop/app/controlplane/internal/oidcauthenticator"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

const testOIDCClientID = "chainloop"

// fakeIDP is an OIDC provider that signs an ID token with the claims of the test
type fakeIDP struct {
	*httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	idp := &fakeIDP{key: key}
	mux := http.NewServeMux()
	provider := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "k", Algorithm: "RS256"}}}
	mux.Handle("/", provider)
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		claims := map[string]any{"iss": idp.URL, "aud": testOIDCClientID, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}
		for k, v := range idp.claims {
			claims[k] = v
		}
		raw, err := json.Marshal(claims)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		signed := oidctest.SignIDToken(key, "k", "RS256", string(raw))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "token_type": "Bearer", "expires_in": 60, "id_token": signed})
	})

	idp.Server = httptest.NewServer(mux)
	provider.SetIssuer(idp.URL)
	t.Cleanup(idp.Close)
	return idp
}

type authCallbackIntegrationSuite struct {
	testhelpers.UseCasesEachTestSuite
	idp *fakeIDP
	svc *AuthService
}

func TestAuthCallbackIntegration(t *testing.T) {
	suite.Run(t, new(authCallbackIntegrationSuite))
}

func (s *authCallbackIntegrationSuite) SetupTest() {
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T())
	s.idp = newFakeIDP(s.T())

	s.svc = newHandoffTestService(nil, &fakeLoginHandoffs{}, nil)
	s.svc.authConfig.Oidc = &conf.Auth_OIDC{}
	s.svc.AuthURLs = &AuthURLs{Login: "https://cp.example/auth/login"}
	s.svc.userUseCase = s.User
	s.svc.orgInvitesUseCase = s.OrgInvitation

	var err error
	s.svc.authenticator, err = authenticator.NewOIDC(s.idp.URL, testOIDCClientID, "secret", "https://cp.example/auth/callback")
	s.Require().NoError(err)
}

func (s *authCallbackIntegrationSuite) login(claims map[string]any) *httptest.ResponseRecorder {
	s.idp.claims = claims

	r := httptest.NewRequest(http.MethodGet, AuthCallbackPath+"?code=c&state=st", nil)
	for name, value := range map[string]string{cookieOauthStateName: "st", cookieCallback: "", cookieLongLived: ""} {
		r.AddCookie(&http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}

	w := httptest.NewRecorder()
	s.svc.RegisterCallbackHandler().ServeHTTP(w, r)
	return w
}

func (s *authCallbackIntegrationSuite) TestLogin() {
	ctx := context.Background()
	existing, err := s.User.UpsertByEmail(ctx, "user@corp.com", nil)
	s.Require().NoError(err)

	// In order, each login sees the links of the previous ones
	logins := []struct {
		name     string
		claims   map[string]any
		wantCode int
	}{
		{"an existing account gets linked", map[string]any{"sub": "a", "email": "User@corp.com"}, http.StatusOK},
		{"the email changed", map[string]any{"sub": "a", "email": "renamed@corp.com"}, http.StatusOK},
		{"another subject with the same email", map[string]any{"sub": "b", "email": "user@corp.com", "email_verified": true}, http.StatusForbidden},
		{"another subject with the email as username", map[string]any{"sub": "b", "email": "b@corp.com", "preferred_username": "user@corp.com"}, http.StatusForbidden},
		{"a new user, not reported as verified", map[string]any{"sub": "c", "email": "c@corp.com", "email_verified": false}, http.StatusOK},
		{"a new user with no email", map[string]any{"sub": "d"}, http.StatusForbidden},
	}
	for _, tc := range logins {
		s.Run(tc.name, func() {
			w := s.login(tc.claims)
			s.Equal(tc.wantCode, w.Code)
			s.Equal(tc.wantCode == http.StatusOK, strings.Contains(w.Body.String(), "eyJ"))
		})
	}

	u, err := s.User.UpsertByIdentity(ctx, &biz.ExternalIdentity{Issuer: s.idp.URL, Subject: "a"}, nil)
	s.Require().NoError(err)
	s.Equal(existing.ID, u.ID)
}

func (s *authCallbackIntegrationSuite) TestRequireEmailVerified() {
	s.svc.authConfig.Oidc = &conf.Auth_OIDC{RequireEmailVerified: true}

	testCases := []struct {
		name     string
		claims   map[string]any
		wantCode int
	}{
		{"true", map[string]any{"email_verified": true}, http.StatusOK},
		{"true as a string", map[string]any{"email_verified": "true"}, http.StatusOK},
		{"false", map[string]any{"email_verified": false}, http.StatusForbidden},
		{"false as a string", map[string]any{"email_verified": "false"}, http.StatusForbidden},
		{"unexpected value", map[string]any{"email_verified": 1}, http.StatusForbidden},
		{"null", map[string]any{"email_verified": nil}, http.StatusForbidden},
		{"no claim", map[string]any{}, http.StatusForbidden},
	}
	for _, tc := range testCases {
		s.Run(tc.name, func() {
			tc.claims["sub"], tc.claims["email"] = tc.name, uuid.NewString()+"@corp.com"
			s.Equal(tc.wantCode, s.login(tc.claims).Code)
		})
	}

	s.Run("a refusal goes to the custom login page", func() {
		s.svc.AuthURLs = &AuthURLs{Login: "https://app.example/login", loginIsOverridden: true}
		w := s.login(map[string]any{"sub": "s", "email": "s@corp.com", "email_verified": false})
		location, err := url.Parse(w.Header().Get("Location"))
		s.Require().NoError(err)
		s.Equal("app.example", location.Host)
		s.Contains(location.Query().Get(oidcErrorParam), "not verified")
	})
}
