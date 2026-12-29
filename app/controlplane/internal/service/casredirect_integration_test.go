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
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/authz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/blobmanager/oci"
	creds "github.com/chainloop-dev/chainloop/pkg/credentials/mocks"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

const (
	digestProjectA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestProjectB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	digestOrgWide  = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	digestUnmapped = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

// Regression tests for PFM-6716: a project-scoped API token must not be able to resolve a CAS
// mapping outside its project through any of the two download endpoints, GetDownloadURL and
// CASCredentialsService.Get, which share the same mapping lookup.
type casDownloadRBACIntegrationSuite struct {
	testhelpers.UseCasesEachTestSuite
	org                *biz.Organization
	projectA, projectB *biz.Project
	backend            *biz.CASBackend
	projectToken       *biz.APIToken
	orgToken           *biz.APIToken
	redirectSvc        *CASRedirectService
	credentialsSvc     *CASCredentialsService
}

func (s *casDownloadRBACIntegrationSuite) SetupTest() {
	credsWriter := creds.NewReaderWriter(s.T())
	credsWriter.On("SaveCredentials", mock.Anything, mock.Anything, mock.Anything).Return("stored-OCI-secret", nil)

	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T(), testhelpers.WithCredsReaderWriter(credsWriter))

	ctx := context.Background()
	var err error

	s.org, err = s.Organization.Create(ctx, "cas-download-rbac-org")
	s.Require().NoError(err)

	s.projectA, err = s.Project.Create(ctx, s.org.ID, "project-a")
	s.Require().NoError(err)
	s.projectB, err = s.Project.Create(ctx, s.org.ID, "project-b")
	s.Require().NoError(err)

	s.backend, err = s.CASBackend.Create(ctx, s.org.ID, "rbac-backend", "my-location", "backend for RBAC tests", oci.ProviderID, nil, true, false, nil)
	s.Require().NoError(err)

	// A token confined to project A and an org-wide token, both carrying the default
	// artifact-download policy.
	s.projectToken, err = s.APIToken.Create(ctx, "token-project-a", nil, nil, &s.org.ID, biz.APITokenWithProject(s.projectA))
	s.Require().NoError(err)
	s.orgToken, err = s.APIToken.Create(ctx, "token-org", nil, nil, &s.org.ID)
	s.Require().NoError(err)

	// Artifacts scoped to each project plus one with no scope at all, reachable with
	// organization-wide access only.
	for digest, project := range map[string]*biz.Project{
		digestProjectA: s.projectA,
		digestProjectB: s.projectB,
	} {
		_, err = s.CASMapping.Create(ctx, digest, s.backend.ID.String(), &biz.CASMappingCreateOpts{ProjectID: &project.ID})
		s.Require().NoError(err)
	}

	_, err = s.CASMapping.Create(ctx, digestOrgWide, s.backend.ID.String(), nil)
	s.Require().NoError(err)

	// Services wired as in production, with a throwaway EC key for the CAS JWT builder.
	casUC, err := biz.NewCASCredentialsUseCase(&conf.Auth{CasRobotAccountPrivateKeyPath: s.writeECPrivateKey()})
	s.Require().NoError(err)

	authzUC := biz.NewAuthzUseCase(&biz.AuthzUseCaseConfig{
		CasbinEnforcer: s.Enforcer,
		APITokenRepo:   s.Repos.APITokenRepo,
		Logger:         s.L,
	})

	s.redirectSvc, err = NewCASRedirectService(s.CASMapping, casUC, &conf.Bootstrap_CASServer{DownloadUrl: "https://cas.example.test/download"}, newHandoffTestService(nil, &fakeLoginHandoffs{}, nil))
	s.Require().NoError(err)

	s.credentialsSvc = NewCASCredentialsService(casUC, s.CASMapping, s.CASBackend, authzUC)
}

func (s *casDownloadRBACIntegrationSuite) TestGetDownloadURL() {
	s.Run("malformed digest does not expose internal error wrapping", func() {
		user, err := s.User.UpsertByEmail(context.Background(), "malformed-digest@example.com", nil)
		s.Require().NoError(err)
		_, err = s.Membership.Create(context.Background(), s.org.ID, user.ID)
		s.Require().NoError(err)

		ctx := entities.WithCurrentUser(context.Background(), &entities.User{ID: user.ID, Email: user.Email})
		ctx = entities.WithCurrentOrg(ctx, &entities.Org{ID: s.org.ID, Name: s.org.Name})

		_, err = s.redirectSvc.GetDownloadURL(ctx, &pb.GetDownloadURLRequest{Digest: "sha256:malformed"})
		s.Require().Error(err)
		s.True(kerrors.IsBadRequest(err), "expected bad request, got %v", err)

		got := kerrors.FromError(err)
		s.Contains(got.GetMessage(), "invalid digest format")
		s.NotContains(got.GetMessage(), "cas mapping")
		// the server logs keep the whole chain
		s.ErrorContains(got.Unwrap(), "failed to find cas mapping")
	})

	s.Run("project-scoped token cannot download another project's artifact", func() {
		_, err := s.redirectSvc.GetDownloadURL(s.ctxForToken(s.projectToken), &pb.GetDownloadURLRequest{Digest: digestProjectB})
		s.Require().Error(err)
		s.True(kerrors.IsNotFound(err), "expected not found, got %v", err)
	})

	s.Run("project-scoped token cannot download an org-wide artifact", func() {
		_, err := s.redirectSvc.GetDownloadURL(s.ctxForToken(s.projectToken), &pb.GetDownloadURLRequest{Digest: digestOrgWide})
		s.Require().Error(err)
		s.True(kerrors.IsNotFound(err), "expected not found, got %v", err)
	})

	s.Run("project-scoped token can download its own project's artifact", func() {
		resp, err := s.redirectSvc.GetDownloadURL(s.ctxForToken(s.projectToken), &pb.GetDownloadURLRequest{Digest: digestProjectA})
		s.Require().NoError(err)
		s.Contains(resp.GetResult().GetUrl(), digestProjectA)
	})

	s.Run("org-scoped token still reaches the whole organization", func() {
		for _, digest := range []string{digestProjectA, digestProjectB, digestOrgWide} {
			resp, err := s.redirectSvc.GetDownloadURL(s.ctxForToken(s.orgToken), &pb.GetDownloadURLRequest{Digest: digest})
			s.Require().NoError(err)
			s.Contains(resp.GetResult().GetUrl(), digest)
		}
	})
}

func (s *casDownloadRBACIntegrationSuite) TestCASCredentialsGet() {
	s.Run("project-scoped token cannot get downloader credentials for another project's artifact", func() {
		_, err := s.credentialsSvc.Get(s.ctxForToken(s.projectToken), &pb.CASCredentialsServiceGetRequest{
			Digest: digestProjectB,
			Role:   pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER,
		})
		s.Require().Error(err)
		s.True(kerrors.IsForbidden(err), "expected forbidden, got %v", err)
	})

	s.Run("project-scoped token cannot get downloader credentials for an org-wide artifact", func() {
		_, err := s.credentialsSvc.Get(s.ctxForToken(s.projectToken), &pb.CASCredentialsServiceGetRequest{
			Digest: digestOrgWide,
			Role:   pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER,
		})
		s.Require().Error(err)
		s.True(kerrors.IsForbidden(err), "expected forbidden, got %v", err)
	})

	s.Run("project-scoped token can get downloader credentials for its own project's artifact", func() {
		resp, err := s.credentialsSvc.Get(s.ctxForToken(s.projectToken), &pb.CASCredentialsServiceGetRequest{
			Digest: digestProjectA,
			Role:   pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER,
		})
		s.Require().NoError(err)
		s.NotEmpty(resp.GetResult().GetToken())
	})

	s.Run("org-scoped token still reaches the whole organization", func() {
		resp, err := s.credentialsSvc.Get(s.ctxForToken(s.orgToken), &pb.CASCredentialsServiceGetRequest{
			Digest: digestProjectB,
			Role:   pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER,
		})
		s.Require().NoError(err)
		s.NotEmpty(resp.GetResult().GetToken())
	})
}

// Download credentials are always scoped to the requested digest, whether or not the caller asks for
// it. Upload credentials are scoped on request only (SEC-634).
func (s *casDownloadRBACIntegrationSuite) TestDigestScopedTokens() {
	const (
		downloader = pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER
		uploader   = pb.CASCredentialsServiceGetRequest_ROLE_UPLOADER
	)

	credentialsCases := []struct {
		name           string
		token          *biz.APIToken
		role           pb.CASCredentialsServiceGetRequest_Role
		digest         string
		scopeToDigest  bool
		wantDigest     string
		wantBadRequest bool
	}{
		{name: "downloader is scoped by default", token: s.projectToken, role: downloader, digest: digestProjectA, wantDigest: digestProjectA},
		{name: "downloader, scope requested", token: s.projectToken, role: downloader, digest: digestProjectA, scopeToDigest: true, wantDigest: digestProjectA},
		{name: "uploader is not scoped by default", token: s.orgToken, role: uploader, digest: digestProjectA},
		{name: "uploader, scope requested", token: s.orgToken, role: uploader, digest: digestProjectA, scopeToDigest: true, wantDigest: digestProjectA},
		{name: "uploader does not require a digest", token: s.orgToken, role: uploader},
		{name: "scoped uploader requires a digest", token: s.orgToken, role: uploader, scopeToDigest: true, wantBadRequest: true},
		{name: "invalid digest", token: s.orgToken, role: uploader, digest: "sha256:nothex", scopeToDigest: true, wantBadRequest: true},
	}

	for _, tc := range credentialsCases {
		s.Run("CASCredentialsService.Get: "+tc.name, func() {
			resp, err := s.credentialsSvc.Get(s.ctxForToken(tc.token), &pb.CASCredentialsServiceGetRequest{
				Digest:        tc.digest,
				Role:          tc.role,
				ScopeToDigest: tc.scopeToDigest,
			})
			if tc.wantBadRequest {
				s.True(kerrors.IsBadRequest(err), "expected bad request, got %v", err)
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantDigest, s.casClaims(resp.GetResult().GetToken()).Digest)
		})
	}

	for _, scopeToDigest := range []bool{false, true} {
		s.Run(fmt.Sprintf("GetDownloadURL: scope_to_digest=%t", scopeToDigest), func() {
			resp, err := s.redirectSvc.GetDownloadURL(s.ctxForToken(s.projectToken), &pb.GetDownloadURLRequest{
				Digest:        digestProjectA,
				ScopeToDigest: scopeToDigest, //nolint:staticcheck // old clients still send the deprecated field
			})
			s.Require().NoError(err)

			u, err := url.Parse(resp.GetResult().GetUrl())
			s.Require().NoError(err)
			s.Equal(digestProjectA, s.casClaims(u.Query().Get("t")).Digest)
		})
	}
}

// An organization admin falls back to the default backend when no mapping is found, so the digest
// requirement and the scope must hold on that path too.
func (s *casDownloadRBACIntegrationSuite) TestDownloaderCredentialsDefaultBackendFallback() {
	ctx := context.Background()
	user, err := s.User.UpsertByEmail(ctx, "cas-admin@example.test", nil)
	s.Require().NoError(err)
	_, err = s.Membership.Create(ctx, s.org.ID, user.ID, biz.WithMembershipRole(authz.RoleAdmin), biz.WithCurrentMembership())
	s.Require().NoError(err)

	ctx = entities.WithCurrentOrg(ctx, &entities.Org{ID: s.org.ID, Name: s.org.Name})
	ctx = entities.WithCurrentUser(ctx, &entities.User{ID: user.ID, Email: user.Email})
	ctx = usercontext.WithAuthzSubject(ctx, string(authz.RoleAdmin))

	s.Run("a digest is required", func() {
		_, err := s.credentialsSvc.Get(ctx, &pb.CASCredentialsServiceGetRequest{Role: pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER})
		s.True(kerrors.IsBadRequest(err), "expected bad request, got %v", err)
	})

	s.Run("the token is scoped to a digest with no mapping", func() {
		resp, err := s.credentialsSvc.Get(ctx, &pb.CASCredentialsServiceGetRequest{Role: pb.CASCredentialsServiceGetRequest_ROLE_DOWNLOADER, Digest: digestUnmapped})
		s.Require().NoError(err)
		s.Equal(digestUnmapped, s.casClaims(resp.GetResult().GetToken()).Digest)
	})
}

// casClaims decodes the claims of a CAS token without verifying its signature
func (s *casDownloadRBACIntegrationSuite) casClaims(token string) *casJWT.Claims {
	claims := &casJWT.Claims{}
	_, _, err := jwt.NewParser().ParseUnverified(token, claims)
	s.Require().NoError(err)

	return claims
}

// ctxForToken builds a context equivalent to the one the authz middlewares produce for an
// API-token authenticated call: current org, current API token and the api-token authz subject.
func (s *casDownloadRBACIntegrationSuite) ctxForToken(token *biz.APIToken) context.Context {
	ctx := entities.WithCurrentOrg(context.Background(), &entities.Org{ID: s.org.ID, Name: s.org.Name})
	ctx = entities.WithCurrentAPIToken(ctx, &entities.APIToken{
		ID:         token.ID.String(),
		Name:       token.Name,
		ProjectID:  token.ProjectID,
		Scope:      token.Scope,
		ScopeID:    token.ScopeID,
		ProjectIDs: token.ProjectIDs,
	})

	return usercontext.WithAuthzSubject(ctx, (&authz.SubjectAPIToken{ID: token.ID.String()}).String())
}

func (s *casDownloadRBACIntegrationSuite) writeECPrivateKey() string {
	// The CAS JWT builder signs with ES512, which requires a P-521 curve.
	key, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	s.Require().NoError(err)

	der, err := x509.MarshalECPrivateKey(key)
	s.Require().NoError(err)

	path := filepath.Join(s.T().TempDir(), "cas-key.pem")
	s.Require().NoError(os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0o600))

	return path
}

func TestCASDownloadRBACIntegration(t *testing.T) {
	suite.Run(t, new(casDownloadRBACIntegrationSuite))
}
