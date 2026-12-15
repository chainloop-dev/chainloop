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

// Package sentrycontext adds the account of a control plane request to its Sentry scope.
// The request hub and the information that all services share are in pkg/sentrycontext.
package sentrycontext

import (
	"context"

	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	sentryhub "github.com/chainloop-dev/chainloop/pkg/sentrycontext"

	"github.com/getsentry/sentry-go"
	"github.com/go-kratos/kratos/v2/middleware"
)

// NewSentryContext returns a middleware that adds context to Sentry for the current request
// that will be sent along with the error if one occurs.
// It sets the scope of the request hub that sentryhub.NewSentryHub added, and adds that hub if it is missing.
func NewSentryContext() middleware.Middleware {
	return sentryhub.ConfigureScope(configureScope)
}

// configureScope sets the account and request information of the current request on the scope
func configureScope(ctx context.Context, scope *sentry.Scope, req any) {
	org := entities.CurrentOrg(ctx)
	user := entities.CurrentUser(ctx)
	apiToken := entities.CurrentAPIToken(ctx)
	role := usercontext.CurrentAuthzSubject(ctx)

	scope.SetContext("Account", buildAuthContext(user, apiToken, org, role))
	scope.SetContext("Request", sentryhub.RequestContext(ctx, req))

	if org != nil {
		scope.SetTag(sentryhub.TagOrgID, org.ID)
		scope.SetTag(sentryhub.TagOrgName, org.Name)
	}
}

// buildAuthContext creates a map of the user and membership information
func buildAuthContext(user *entities.User, apiToken *entities.APIToken, org *entities.Org, role string) map[string]any {
	if org == nil {
		return nil
	}

	val := map[string]any{
		"orgID":   org.ID,
		"orgName": org.Name,
		"role":    role,
	}

	if user != nil {
		val["id"] = user.ID
		val["serviceAccount"] = false
	} else if apiToken != nil {
		val["id"] = apiToken.ID
		val["serviceAccount"] = true
	}

	return val
}
