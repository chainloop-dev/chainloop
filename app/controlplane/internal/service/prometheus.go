//
// Copyright 2024 The Chainloop Authors.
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

	"github.com/chainloop-dev/chainloop/app/controlplane/internal/usercontext"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/biz"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/jwt/apitoken"

	jwtmiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/prometheus/common/expfmt"
)

const (
	// PrometheusMetricsPath is the path for the Prometheus metrics
	PrometheusMetricsPath = "/prom/{org_name}/metrics"
)

// PrometheusService is the prometheus service
type PrometheusService struct {
	*service
	// Use Cases
	prometheusUseCase   *biz.PrometheusUseCase
	organizationUseCase *biz.OrganizationUseCase
	apiTokenUseCase     *biz.APITokenUseCase
}

// NewPrometheusService creates a new prometheus service
func NewPrometheusService(orgUseCase *biz.OrganizationUseCase, prometheusUseCase *biz.PrometheusUseCase, apiTokenUseCase *biz.APITokenUseCase, opts ...NewOpt) *PrometheusService {
	return &PrometheusService{
		organizationUseCase: orgUseCase,
		prometheusUseCase:   prometheusUseCase,
		apiTokenUseCase:     apiTokenUseCase,
		service:             newService(opts...),
	}
}

// MetricsRequestHandler is the handler for the metrics request. It fetches the Prometheus registry
// and if found, retrieves all metrics in Prometheus format.
func (p *PrometheusService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Extract org_name from the URL path
	orgName, ok := mux.Vars(r)["org_name"]
	if !ok {
		http.Error(w, "Error extracting organization name from URL path", http.StatusBadRequest)
		return
	}

	// Extracts the organization name from the request
	rawClaims, ok := jwtmiddleware.FromContext(r.Context())
	if !ok {
		http.Error(w, "Error extracting claims from context", http.StatusInternalServerError)
		return
	}

	apiTokenClaims, ok := rawClaims.(*apitoken.CustomClaims)
	if !ok {
		http.Error(w, "Error extracting API Token claims", http.StatusInternalServerError)
		return
	}

	org, err := p.organizationOfAPIToken(r.Context(), apiTokenClaims)
	if usercontext.IsInvalidAPIToken(err) || errors.Is(err, errNoTokenOrganization) || biz.IsNotFound(err) {
		p.log.Debugw("msg", "metrics request rejected", "error", err)
		http.Error(w, "Invalid API token", http.StatusUnauthorized)
		return
	} else if err != nil {
		p.log.Errorw("msg", "error checking the API token of a metrics request", "error", err)
		http.Error(w, "Error checking the API token", http.StatusInternalServerError)
		return
	}

	// The org_name claim is not trusted: a renamed organization frees its old name for another organization.
	if org.Name != orgName {
		http.Error(w, "The organization of the API token does not match the organization in the request", http.StatusForbidden)
		return
	}

	// Checks if the organization has a Prometheus integration activated
	if !p.prometheusUseCase.OrganizationHasRegistry(orgName) {
		http.Error(w, "Organization does not have a Prometheus integration activated", http.StatusNotFound)
		return
	}

	// Fetches the Prometheus registry for the organization
	reg := p.prometheusUseCase.GetRegistryByOrganizationName(orgName)
	if reg == nil {
		http.Error(w, "Error fetching Prometheus registry", http.StatusInternalServerError)
		return
	}

	// Gathers the metrics
	gather, err := reg.Gather()
	if err != nil {
		http.Error(w, "Error gathering metrics", http.StatusInternalServerError)
		return
	}

	// Encode and write the metrics to the response
	contentType := expfmt.Negotiate(r.Header)
	w.Header().Set("Content-Type", string(contentType))
	w.WriteHeader(http.StatusOK)

	enc := expfmt.NewEncoder(w, contentType)
	for _, mf := range gather {
		if err := enc.Encode(mf); err != nil {
			http.Error(w, "Error encoding metrics", http.StatusInternalServerError)
			return
		}
	}
}

// organizationOfAPIToken verifies the token row and returns the organization that it points to by ID.
func (p *PrometheusService) organizationOfAPIToken(ctx context.Context, claims *apitoken.CustomClaims) (*biz.Organization, error) {
	token, err := usercontext.VerifyAPIToken(ctx, p.apiTokenUseCase, claims, p.log)
	if err != nil {
		return nil, err
	}

	if token.OrganizationID == uuid.Nil {
		return nil, errNoTokenOrganization
	}

	return p.organizationUseCase.FindByID(ctx, token.OrganizationID.String())
}

var errNoTokenOrganization = errors.New("API token has no organization")
