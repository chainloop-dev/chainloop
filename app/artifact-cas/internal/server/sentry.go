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

	casJWT "github.com/chainloop-dev/chainloop/internal/robotaccount/cas"
	"github.com/chainloop-dev/chainloop/pkg/sentrycontext"
	"github.com/getsentry/sentry-go"
	jwtMiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
)

// configureSentryScope adds the request and its organization, from the claims of
// its CAS token, to the Sentry scope of a request. It runs after authentication.
func configureSentryScope(ctx context.Context, scope *sentry.Scope, req any) {
	scope.SetContext("Request", sentrycontext.RequestContext(ctx, req))

	// The claims are read directly: an error of a token that the service refuses, such as
	// one with a wrong role, also tells its org
	rawClaims, _ := jwtMiddleware.FromContext(ctx)
	if claims, ok := rawClaims.(*casJWT.Claims); ok && claims.OrgID != "" {
		scope.SetTag(sentrycontext.TagOrgID, claims.OrgID)
	}
}
