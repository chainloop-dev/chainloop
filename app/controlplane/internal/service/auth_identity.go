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
	"encoding/json"
	"net/mail"
	"net/url"
	"strings"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
)

// upstreamOIDCclaims are the claims of the ID token that we use
type upstreamOIDCclaims struct {
	Email string `json:"email"`
	// Not all the providers send it, for example Microsoft Entra does not
	EmailVerified oidcBool `json:"email_verified"`
	// An email-like username. In Microsoft Entra it is the User Principal Name, which might differ from the email
	// https://learn.microsoft.com/en-us/entra/identity/authentication/howto-authentication-use-email-signin
	// https://learn.microsoft.com/en-us/entra/identity-platform/id-token-claims-reference
	PreferredUsername string `json:"preferred_username"`
	// Immutable identifier of the user in a Microsoft Entra tenant
	ObjectID   string   `json:"oid"`
	FamilyName string   `json:"family_name"`
	GivenName  string   `json:"given_name"`
	Groups     []string `json:"groups"`
}

// oidcBool is a boolean claim that some providers send as a string. Any value other than true is false
type oidcBool bool

func (b *oidcBool) UnmarshalJSON(data []byte) error {
	raw := string(data)
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		raw = s
	}

	*b = oidcBool(strings.EqualFold(raw, "true"))
	return nil
}

// Will retrieve the email from the preferred username if it's a valid email
// or fallback to the email field
func (c *upstreamOIDCclaims) preferredEmail() string {
	if c.PreferredUsername != "" {
		// validate that this is an email since according to the Entra spec this might be a phone or username
		if _, err := mail.ParseAddress(c.PreferredUsername); err == nil {
			return c.PreferredUsername
		}
	}

	return c.Email
}

// Dex builds the subject from the ID of the user and the connector. Its static users have an optional ID,
// and all those without one share this subject: an empty user ID in the "local" connector
const dexSharedSubject = "EgVsb2NhbA"

// identity returns the identity of a verified ID token. The username is not covered by the email_verified
// claim, so it is not used when the operator requires verified emails
func (c *upstreamOIDCclaims) identity(issuer, subject string, requireEmailVerified bool) *biz.ExternalIdentity {
	id := &biz.ExternalIdentity{Issuer: issuer, Subject: subject, Email: c.preferredEmail()}
	if requireEmailVerified {
		id.Email = c.Email
	}

	switch {
	case subject == dexSharedSubject:
		id.Subject = ""
	case c.ObjectID != "" && isEntraTenant(issuer):
		// The subject of Entra changes with the app registration, the object ID does not
		id.Subject = c.ObjectID
	}

	return id
}

const schemeHTTPS = "https"

// Issuer hosts of Microsoft Entra ID, v1.0 and v2.0 endpoints of the public and national clouds. Azure AD
// B2C and Entra External ID use other hosts
var entraIssuerHosts = map[string]struct{}{
	"login.microsoftonline.com":        {},
	"login.microsoftonline.us":         {},
	"login.partner.microsoftonline.cn": {},
	"login.chinacloudapi.cn":           {},
	"sts.windows.net":                  {},
	"sts.chinacloudapi.cn":             {},
}

// Tenant of the personal Microsoft accounts, anyone can create one
const entraConsumersTenant = "9188040d-6c67-4c5b-b112-36a304b66dad"

// isEntraTenant tells if the issuer is the Microsoft Entra tenant of an organization. The issuer of an ID token
// always is the configured one, so a token of another tenant never gets here
func isEntraTenant(issuer string) bool {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != schemeHTTPS {
		return false
	}

	if _, ok := entraIssuerHosts[strings.ToLower(u.Host)]; !ok {
		return false
	}

	tenant, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	return tenant != "" && !strings.EqualFold(tenant, entraConsumersTenant)
}
