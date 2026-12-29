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
	"encoding/json"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaimsIdentity(t *testing.T) {
	const (
		entraV2 = "https://login.microsoftonline.com/3f1c2a7e-0000-4000-8000-000000000001/v2.0"
		entraV1 = "https://sts.windows.net/3f1c2a7e-0000-4000-8000-000000000001/"
		generic = "https://idp.example.com"
	)

	testCases := []struct {
		name            string
		issuer          string
		subject         string
		claims          string
		requireVerified bool
		want            biz.ExternalIdentity
	}{
		{
			name:   "entra v2 uses the object ID and the username",
			issuer: entraV2, subject: "pairwise",
			claims: `{"oid":"object-1","email":"mail@corp.com","preferred_username":"upn@corp.com"}`,
			want:   biz.ExternalIdentity{Subject: "object-1", Email: "upn@corp.com"},
		},
		{
			name:   "entra v1 has no username",
			issuer: entraV1, subject: "pairwise",
			claims: `{"oid":"object-1","email":"mail@corp.com"}`,
			want:   biz.ExternalIdentity{Subject: "object-1", Email: "mail@corp.com"},
		},
		{
			name:   "entra with no object ID",
			issuer: entraV2, subject: "pairwise",
			claims: `{"email":"mail@corp.com","preferred_username":"+34600000000"}`,
			want:   biz.ExternalIdentity{Subject: "pairwise", Email: "mail@corp.com"},
		},
		{
			name:   "object ID of another provider",
			issuer: "https://login.microsoftonline.com.example.org/tenant/v2.0", subject: "s",
			claims: `{"oid":"object-1","email":"mail@corp.com"}`,
			want:   biz.ExternalIdentity{Subject: "s", Email: "mail@corp.com"},
		},
		{
			name:   "username that is an email",
			issuer: generic, subject: "s",
			claims: `{"email":"mail@corp.com","email_verified":false,"preferred_username":"username@corp.com"}`,
			want:   biz.ExternalIdentity{Subject: "s", Email: "username@corp.com"},
		},
		{
			name:   "verified emails required, the username is not used",
			issuer: generic, subject: "s", requireVerified: true,
			claims: `{"email":"mail@corp.com","email_verified":true,"preferred_username":"username@corp.com"}`,
			want:   biz.ExternalIdentity{Subject: "s", Email: "mail@corp.com"},
		},
		{
			name:   "dex static user with no ID has no usable subject",
			issuer: "http://0.0.0.0:5556/dex", subject: dexSharedSubject,
			claims: `{"email":"mail@corp.com","email_verified":true}`,
			want:   biz.ExternalIdentity{Email: "mail@corp.com"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			claims := &upstreamOIDCclaims{}
			require.NoError(t, json.Unmarshal([]byte(tc.claims), claims))

			tc.want.Issuer = tc.issuer
			assert.Equal(t, &tc.want, claims.identity(tc.issuer, tc.subject, tc.requireVerified))
		})
	}
}
