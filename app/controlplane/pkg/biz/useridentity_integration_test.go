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
package biz_test

import (
	"context"
	"sync"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz/testhelpers"
	"github.com/stretchr/testify/suite"
)

const (
	testIssuer  = "https://idp.example.com"
	otherIssuer = "https://other-idp.example.com"
)

type userIdentityIntegrationTestSuite struct {
	testhelpers.UseCasesEachTestSuite
}

func TestUserIdentityUseCase(t *testing.T) {
	suite.Run(t, new(userIdentityIntegrationTestSuite))
}

func (s *userIdentityIntegrationTestSuite) SetupTest() {
	s.TestingUseCases = testhelpers.NewTestingUseCases(s.T())
}

func newIdentity(issuer, subject, email string) *biz.ExternalIdentity {
	return &biz.ExternalIdentity{Issuer: issuer, Subject: subject, Email: email}
}

func (s *userIdentityIntegrationTestSuite) TestUpsertByIdentity() {
	const email = "user@corp.com"

	testCases := []struct {
		name string
		// identities that log in before, to an account created by email only
		linked []*biz.ExternalIdentity
		login  *biz.ExternalIdentity
		// the login gets the existing account, a new one, or an error
		wantNew     bool
		wantRefused bool
	}{
		{name: "existing account", login: newIdentity(testIssuer, "a", email)},
		{name: "existing account, different case", login: newIdentity(testIssuer, "a", "USER@corp.com")},
		{
			name:   "linked account, email changed",
			linked: []*biz.ExternalIdentity{newIdentity(testIssuer, "a", email)},
			login:  newIdentity(testIssuer, "a", "renamed@corp.com"),
		},
		{
			name:   "linked account, no email",
			linked: []*biz.ExternalIdentity{newIdentity(testIssuer, "a", email)},
			login:  newIdentity(testIssuer, "a", ""),
		},
		{
			// A user has one identity for each issuer
			name:        "second identity",
			linked:      []*biz.ExternalIdentity{newIdentity(testIssuer, "google-oauth2|a", email)},
			login:       newIdentity(testIssuer, "auth0|b", email),
			wantRefused: true,
		},
		{
			name:        "no subject, account linked to another identity",
			linked:      []*biz.ExternalIdentity{newIdentity(testIssuer, "a", email)},
			login:       newIdentity(testIssuer, "", email),
			wantRefused: true,
		},
		{
			name:   "the operator changed the provider",
			linked: []*biz.ExternalIdentity{newIdentity(otherIssuer, "a", email)},
			login:  newIdentity(testIssuer, "a", email),
		},
		{name: "new user", login: newIdentity(testIssuer, "a", "new@corp.com"), wantNew: true},
		{name: "new user, no email", login: newIdentity(testIssuer, "a", ""), wantRefused: true},
		{name: "no subject", login: newIdentity(testIssuer, "", email)},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			ctx := context.Background()
			existing, err := s.User.UpsertByEmail(ctx, email, nil)
			s.Require().NoError(err)
			// The identities are deleted with their user, so the next case starts clean
			defer func() { s.NoError(s.User.DeleteUser(ctx, existing.ID)) }()

			for _, i := range tc.linked {
				u, err := s.User.UpsertByIdentity(ctx, i, nil)
				s.Require().NoError(err)
				s.Require().Equal(existing.ID, u.ID)
			}

			got, err := s.User.UpsertByIdentity(ctx, tc.login, nil)
			if tc.wantRefused {
				_, refused := biz.AsErrLoginRefused(err)
				s.True(refused, "unexpected error: %v", err)
				return
			}

			s.Require().NoError(err)
			s.Equal(tc.wantNew, got.ID != existing.ID)
			if tc.wantNew {
				defer func() { s.NoError(s.User.DeleteUser(ctx, got.ID)) }()
			}

			// The next login gets the same account
			again, err := s.User.UpsertByIdentity(ctx, tc.login, nil)
			s.Require().NoError(err)
			s.Equal(got.ID, again.ID)
		})
	}
}

// Only one of many different identities can claim an account
func (s *userIdentityIntegrationTestSuite) TestConcurrentFirstLogin() {
	ctx := context.Background()
	_, err := s.User.UpsertByEmail(ctx, "user@corp.com", nil)
	s.Require().NoError(err)

	subjects := []string{"a", "b", "c", "d", "e", "f"}
	errs := make([]error, len(subjects))
	var wg sync.WaitGroup
	for i, subject := range subjects {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.User.UpsertByIdentity(ctx, newIdentity(testIssuer, subject, "user@corp.com"), nil)
		}()
	}
	wg.Wait()

	var linked int
	for _, err := range errs {
		if err == nil {
			linked++
			continue
		}
		_, refused := biz.AsErrLoginRefused(err)
		s.True(refused, "unexpected error: %v", err)
	}
	s.Equal(1, linked)
}
