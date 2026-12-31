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

package policies

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/unmarshal"
	"github.com/chainloop-dev/chainloop/pkg/errorsx"
	"github.com/chainloop-dev/chainloop/pkg/grpcconn"
	"github.com/chainloop-dev/chainloop/pkg/policies"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	policiesEndpoint = "policies"
	validateAction   = "validate"
	groupsEndpoint   = "groups"

	digestParam  = "digest"
	orgNameParam = "organization_name"
	// includeAllVersionsParam is the provider's query parameter that, when set,
	// makes the provider skip CLI-version compatibility resolution and return the
	// true latest revision. The wire name is "include_all_versions" but its real
	// effect is "ignore CLI compatibility gating" (see WithIgnoreCLICompatibility).
	includeAllVersionsParam = "include_all_versions"
	organizationHeader      = "Chainloop-Organization"
)

// PolicyProvider represents an external policy provider
type PolicyProvider struct {
	name, url string
	isDefault bool
}

type ProviderResponse struct {
	// Deprecated: Raw is the preferred approach
	Data             map[string]any `json:"data"`
	Digest           string         `json:"digest"`
	Raw              *RawMessage    `json:"raw"`
	OrganizationName string         `json:"organizationName"`
}

type ValidateRequest struct {
	PolicyAttachment string `json:"policy_attachment"`
}

type ValidateResponse struct {
	Valid            bool     `json:"valid"`
	ValidationErrors []string `json:"validationErrors"`
}

type RawMessage struct {
	Body   []byte `json:"body"`
	Format string `json:"format"`
}

type PolicyReference struct {
	URL    string
	Digest string
}

type ProviderAuthOpts struct {
	Token   string
	OrgName string
	// CLIVersion, when non-empty, is forwarded to the policy provider as the
	// Chainloop-Cli-Version header. It carries the version+edition string of
	// the CLI that originated the request.
	CLIVersion string
}

var (
	ErrNotFound     = fmt.Errorf("policy not found")
	ErrUnauthorized = fmt.Errorf("unauthorized request to policy provider")
)

// UnexpectedStatusError is returned when the policy provider answers with an
// HTTP status that the client does not handle. It has its own type so that
// Sentry does not group it with transport or decode failures.
type UnexpectedStatusError struct {
	// StatusCode is the HTTP status code of the response.
	StatusCode int
}

func (e *UnexpectedStatusError) Error() string {
	return fmt.Sprintf("expected status code 200 but got %d", e.StatusCode)
}

// policyProviderTimeout backstops the outbound call to the policy provider so a
// half-open upstream cannot pin the handler goroutine and its socket indefinitely
// (PFM-8809). It is >= the inbound server deadline so that, with the request
// context threaded through, the inbound deadline is the effective bound and a
// healthy-but-slow fetch is never shortened.
const policyProviderTimeout = 30 * time.Second

// policyHTTPClient replaces http.DefaultClient so the outbound call is bounded by
// a Timeout in addition to the request context carried by each request.
var policyHTTPClient = &http.Client{Timeout: policyProviderTimeout}

// doRequest sends req to the policy provider. A transport failure records the
// stack of the caller, so Sentry groups it by the request that failed.
func doRequest(req *http.Request) (*http.Response, error) {
	resp, err := policyHTTPClient.Do(req)
	if err != nil {
		return nil, errorsx.Errorf("error executing policy request: %w", err)
	}

	return resp, nil
}

// ResolveOption configures a policy or policy-group resolution request.
type ResolveOption func(*resolveOptions)

type resolveOptions struct {
	ignoreCLICompatibility bool
}

func newResolveOptions(opts []ResolveOption) resolveOptions {
	var o resolveOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}

// WithIgnoreCLICompatibility makes the provider skip CLI-version compatibility
// resolution and return the true latest revision instead of the latest revision
// compatible with the requesting CLI version. It is meant for non-CLI callers
// such as the web UI or the control plane. On the wire this sets the
// include_all_versions query parameter.
func WithIgnoreCLICompatibility() ResolveOption {
	return func(o *resolveOptions) {
		o.ignoreCLICompatibility = true
	}
}

// Resolve calls the remote provider for retrieving a policy.
// See WithIgnoreCLICompatibility for the available resolution options.
func (p *PolicyProvider) Resolve(ctx context.Context, policyName, policyOrgName string, authOpts ProviderAuthOpts, opts ...ResolveOption) (*schemaapi.Policy, *PolicyReference, error) {
	if policyName == "" || authOpts.Token == "" {
		return nil, nil, fmt.Errorf("both policyname and auth opts are mandatory")
	}

	// the policy name might include a digest in the form of <name>@sha256:<digest>
	policyName, digest := policies.ExtractDigest(policyName)

	var policy schemaapi.Policy
	endpoint, err := url.JoinPath(p.url, policiesEndpoint, policyName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve policy: %w", err)
	}
	url, err := url.Parse(endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("error parsing policy provider URL: %w", err)
	}
	// we want to override the orgName with the one in the response
	// since we might have resolved it implicitly
	providerDigest, orgName, err := p.queryProvider(ctx, url, digest, policyOrgName, authOpts, &policy, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve policy: %w", err)
	}

	return &policy, createRef(url, policyName, providerDigest, orgName), nil
}

func (p *PolicyProvider) ValidateAttachment(ctx context.Context, att *schemaapi.PolicyAttachment, authOpts ProviderAuthOpts) error {
	endpoint, err := url.JoinPath(p.url, policiesEndpoint, validateAction)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	url, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("error parsing policy provider URL: %w", err)
	}

	attBody, err := protojson.Marshal(att)
	if err != nil {
		return fmt.Errorf("error serializing policy attachment: %w", err)
	}

	validateReq := &ValidateRequest{
		PolicyAttachment: string(attBody),
	}

	reqBody, err := json.Marshal(validateReq)
	if err != nil {
		return fmt.Errorf("error serializing policy validation request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url.String(), bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("error creating policy request: %w", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", authOpts.Token))
	req.Header.Set("Content-Type", "application/json")
	if authOpts.CLIVersion != "" {
		req.Header.Set(grpcconn.CLIVersionHeader, authOpts.CLIVersion)
	}

	// make the request
	resp, err := doRequest(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			// Ignore endpoint not found as it might not be implemented by the provider
			return nil
		case http.StatusUnauthorized, http.StatusForbidden:
			return errorsx.Errorf("%w: %s", ErrUnauthorized, readBodyMsg(resp))
		default:
			return errorsx.WithStack(&UnexpectedStatusError{StatusCode: resp.StatusCode})
		}
	}

	resBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return errorsx.Errorf("error reading validation response: %w", err)
	}

	// unmarshall response
	var response ValidateResponse
	if err := json.Unmarshal(resBytes, &response); err != nil {
		return errorsx.Errorf("error unmarshalling validation response: %w", err)
	}

	if !response.Valid {
		return fmt.Errorf("validation failures: %v", response.ValidationErrors)
	}

	return nil
}

// ResolveGroup calls remote provider for retrieving a policy group definition.
// See WithIgnoreCLICompatibility for the available resolution options.
func (p *PolicyProvider) ResolveGroup(ctx context.Context, groupName, groupOrgName string, authOpts ProviderAuthOpts, opts ...ResolveOption) (*schemaapi.PolicyGroup, *PolicyReference, error) {
	if groupName == "" || authOpts.Token == "" {
		return nil, nil, fmt.Errorf("both policyname and token are mandatory")
	}

	// the policy name might include a digest in the form of <name>@sha256:<digest>
	groupName, digest := policies.ExtractDigest(groupName)

	var group schemaapi.PolicyGroup
	endpoint, err := url.JoinPath(p.url, groupsEndpoint, groupName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve group: %w", err)
	}
	url, err := url.Parse(endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("error parsing policy provider URL: %w", err)
	}
	// we want to override the orgName with the one in the response
	// since we might have resolved it implicitly
	providerDigest, orgName, err := p.queryProvider(ctx, url, digest, groupOrgName, authOpts, &group, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve group: %w", err)
	}

	return &group, createRef(url, groupName, providerDigest, orgName), nil
}

// returns digest, orgname, error
func (p *PolicyProvider) queryProvider(ctx context.Context, url *url.URL, digest, orgName string, authOpts ProviderAuthOpts, out proto.Message, opts ...ResolveOption) (string, string, error) {
	options := newResolveOptions(opts)

	query := url.Query()
	if digest != "" {
		query.Set(digestParam, digest)
	}

	if orgName != "" {
		query.Set(orgNameParam, orgName)
	}

	if options.ignoreCLICompatibility {
		query.Set(includeAllVersionsParam, "true")
	}

	url.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, "GET", url.String(), nil)
	if err != nil {
		return "", "", fmt.Errorf("error creating policy request: %w", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", authOpts.Token))
	if authOpts.OrgName != "" {
		req.Header.Set(organizationHeader, authOpts.OrgName)
	}
	if authOpts.CLIVersion != "" {
		req.Header.Set(grpcconn.CLIVersionHeader, authOpts.CLIVersion)
	}

	// make the request
	resp, err := doRequest(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case http.StatusNotFound:
			return "", "", ErrNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			return "", "", errorsx.Errorf("%w: %s", ErrUnauthorized, readBodyMsg(resp))
		default:
			return "", "", errorsx.WithStack(&UnexpectedStatusError{StatusCode: resp.StatusCode})
		}
	}

	resBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", errorsx.Errorf("error reading policy response: %w", err)
	}

	// unmarshall response
	var response ProviderResponse
	if err := json.Unmarshal(resBytes, &response); err != nil {
		return "", "", errorsx.Errorf("error unmarshalling policy response: %w", err)
	}

	// if raw message is provided, just interpret it as a base64 encoded string
	if response.Raw != nil {
		if err := unmarshalFromRaw(response.Raw, out); err != nil {
			return "", "", errorsx.Errorf("error unmarshalling policy response: %w", err)
		}
	} else if response.Data != nil {
		// extract the policy payload from the query response
		jsonPolicy, err := json.Marshal(response.Data)
		if err != nil {
			return "", "", fmt.Errorf("error marshalling policy response: %w", err)
		}

		if err := protojson.Unmarshal(jsonPolicy, out); err != nil {
			return "", "", errorsx.Errorf("error unmarshalling policy response: %w", err)
		}
	}

	// override the orgName with the one in the response if its provided
	// this is mainly a protection against misconfiguration on the policy provider
	// that might end up wiping out the orgName from the request
	if response.OrganizationName != "" {
		orgName = response.OrganizationName
	}

	return response.Digest, orgName, nil
}

// readBodyMsg reads the response body and extracts a human-readable error message.
// It tries to parse the body as JSON and extract the "reason" field (common in
// Connect/gRPC error responses). Falls back to the raw body, or the HTTP status text.
func readBodyMsg(resp *http.Response) string {
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil || len(body) == 0 {
		return resp.Status
	}

	var structured struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &structured) == nil && structured.Reason != "" {
		return structured.Reason
	}

	return string(body)
}

func unmarshalFromRaw(raw *RawMessage, out proto.Message) error {
	var format unmarshal.RawFormat
	switch raw.Format {
	case "FORMAT_JSON":
		format = unmarshal.RawFormatJSON
	case "FORMAT_YAML":
		format = unmarshal.RawFormatYAML
	case "FORMAT_CUE":
		format = unmarshal.RawFormatCUE
	default:
		return fmt.Errorf("unsupported format: %s", raw.Format)
	}

	err := unmarshal.FromRaw(raw.Body, format, out, false)
	if err != nil {
		return fmt.Errorf("error unmarshalling policy response: %w", err)
	}

	return nil
}

func createRef(policyURL *url.URL, name, digest, orgName string) *PolicyReference {
	refURL := fmt.Sprintf("chainloop://%s/%s", policyURL.Host, name)
	if orgName != "" {
		refURL = fmt.Sprintf("%s?org=%s", refURL, orgName)
	}
	return &PolicyReference{
		URL:    refURL,
		Digest: digest,
	}
}
