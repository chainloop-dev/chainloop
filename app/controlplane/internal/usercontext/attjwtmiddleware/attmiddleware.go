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

package attjwtmiddleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	v1 "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	conf "github.com/chainloop-dev/chainloop/app/controlplane/internal/conf/controlplane/config/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/jwt/apitoken"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/jwt/robotaccount"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/jwt/user"
	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/usercontext/entities"
	"github.com/chainloop-dev/chainloop/pkg/cache"
	errorsAPI "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/transport"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// bearerWord the bearer key word for authorization
	bearerWord string = "Bearer"
	// authorizationKey holds the key used to store the JWT Token in the request tokenHeader.
	authorizationKey string = "Authorization"
	// reason holds the error reason.
	reason string = "UNAUTHORIZED"
	// RobotAccountProviderKey is the key for robot account token provider
	RobotAccountProviderKey = "robotAccountProvider"
	// APITokenProviderKey is the key for api token provider
	APITokenProviderKey = "apiTokenProvider"
	// UserTokenProviderKey is the key for user token provider
	UserTokenProviderKey = "userTokenProvider"
	// FederatedProviderKey is the key for federated token provider
	FederatedProviderKey = "federatedProvider"
)

// FederatedAuthError represents an error from the federated authentication provider
type FederatedAuthError struct {
	StatusCode int
	ErrorCode  int
	Message    string
}

func (e *FederatedAuthError) Error() string {
	return fmt.Sprintf("federated auth error: status=%d, code=%d, message=%s", e.StatusCode, e.ErrorCode, e.Message)
}

func newFederatedAuthError(statusCode, errorCode int, message string) error {
	return &FederatedAuthError{
		StatusCode: statusCode,
		ErrorCode:  errorCode,
		Message:    message,
	}
}

var (
	ErrMissingJwtToken           = errorsAPI.Unauthorized(reason, "JWT token is missing")
	ErrMissingKeyFunc            = errorsAPI.Unauthorized(reason, "keyFunc is missing")
	ErrMissingVerifyAudienceFunc = errorsAPI.Unauthorized(reason, "verifyAudienceFunc is missing")
	ErrTokenInvalid              = errorsAPI.Unauthorized(reason, "Token is invalid")
	ErrTokenExpired              = errorsAPI.Unauthorized(reason, "JWT token has expired")
	ErrTokenParseFail            = errorsAPI.Unauthorized(reason, "Fail to parse JWT token ")
	ErrUnSupportSigningMethod    = errorsAPI.Unauthorized(reason, "Wrong signing method")
	ErrWrongContext              = errorsAPI.Unauthorized(reason, "Wrong context for middleware")
)

// NewRobotAccountProvider return the configuration to validate and verify token issued for Robot Accounts
func NewRobotAccountProvider(signingSecret string) JWTOption {
	return withTokenProvider(
		RobotAccountProviderKey,
		WithClaims(func() jwt.Claims { return &robotaccount.CustomClaims{} }),
		WithVerifyAudienceFunc(func(token *jwt.Token) bool {
			claims, ok := token.Claims.(*robotaccount.CustomClaims)
			if !ok {
				return false
			}
			for _, aud := range []string{robotaccount.Audience, robotaccount.DeprecatedAudience} {
				if claimsHaveAudience(claims, aud) {
					return true
				}
			}
			return false
		}),
		WithSigningMethod(robotaccount.SigningMethod),
		WithKeyFunc(func(_ *jwt.Token) (interface{}, error) {
			// TODO: add support to multiple signing methods and keys
			return []byte(signingSecret), nil
		}),
	)
}

// NewAPITokenProvider return the configuration to validate and verify token issued for API Tokens
func NewAPITokenProvider(signingSecret string) JWTOption {
	return withTokenProvider(
		APITokenProviderKey,
		WithClaims(func() jwt.Claims { return &apitoken.CustomClaims{} }),
		WithVerifyAudienceFunc(func(token *jwt.Token) bool {
			claims, ok := token.Claims.(*apitoken.CustomClaims)
			if !ok {
				return false
			}

			return claimsHaveAudience(claims, apitoken.Audience)
		}),
		WithSigningMethod(user.SigningMethod),
		WithKeyFunc(func(_ *jwt.Token) (interface{}, error) {
			return []byte(signingSecret), nil
		}),
	)
}

func NewUserTokenProvider(signingSecret string) JWTOption {
	return withTokenProvider(
		UserTokenProviderKey,
		WithVerifyAudienceFunc(func(token *jwt.Token) bool {
			genericClaims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				return false
			}

			return claimsHaveAudience(genericClaims, user.Audience)
		}),
		WithSigningMethod(user.SigningMethod),
		WithKeyFunc(func(_ *jwt.Token) (interface{}, error) {
			return []byte(signingSecret), nil
		}),
	)
}

type JWTAuthContext struct {
	Claims      jwt.Claims
	ProviderKey string
	Token       string
}

type authzContextKey struct{}

type JWTOption func(*options)
type TokenProviderOption func(*providerOption)

type VerifyAudienceFunc func(*jwt.Token) bool

type providerOption struct {
	providerKey        string
	signingMethod      jwt.SigningMethod
	keyFunc            jwt.Keyfunc
	claims             func() jwt.Claims
	verifyAudienceFunc VerifyAudienceFunc
}

func WithSigningMethod(method jwt.SigningMethod) TokenProviderOption {
	return func(o *providerOption) {
		o.signingMethod = method
	}
}

func WithClaims(f func() jwt.Claims) TokenProviderOption {
	return func(o *providerOption) {
		o.claims = f
	}
}

func WithKeyFunc(keyFunc jwt.Keyfunc) TokenProviderOption {
	return func(o *providerOption) {
		o.keyFunc = keyFunc
	}
}

func WithVerifyAudienceFunc(f VerifyAudienceFunc) TokenProviderOption {
	return func(o *providerOption) {
		o.verifyAudienceFunc = f
	}
}

type options struct {
	tokenProviders   []providerOption
	federatedAuthURL string
	claimsCache      cache.Cache[*jwt.MapClaims]
}

// WithClaimsCache sets an external cache for federated JWT claims.
func WithClaimsCache(c cache.Cache[*jwt.MapClaims]) JWTOption {
	return func(o *options) { o.claimsCache = c }
}

func withTokenProvider(providerKey string, opts ...TokenProviderOption) JWTOption {
	op := &providerOption{
		providerKey: providerKey,
	}
	for _, opt := range opts {
		opt(op)
	}
	return func(o *options) {
		o.tokenProviders = append(o.tokenProviders, *op)
	}
}

// WithFederatedProvider adds support to ask a third party service to verify the token
// verify URL must be an API that receives a json encoded body with the following structure:
//
//	{
//		"token": "<jwt token>",
//		"org_name": "<organization name>"
//	}
//
// and returns a json with the following structure:
//
//	{
//		"issuerUrl": "<issuer url>",
//		"repository": "<repository>",
//		"orgId": "<organization id>",
//		"orgName": "<organization name>",
//	}
func WithFederatedProvider(conf *conf.FederatedAuthentication) JWTOption {
	return func(o *options) {
		if conf != nil && conf.GetEnabled() && conf.GetUrl() != "" {
			o.federatedAuthURL = conf.GetUrl()
		}
	}
}

// WithJWTMulti creates a custom JWT middleware that configured with different token providers
// tries to run all validations from an incoming token. If one of the providers matches the expected audience
// it gets parsed and sent down to the next middleware. If none matches an error is returned
func WithJWTMulti(l log.Logger, opts ...JWTOption) middleware.Middleware {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}

	logger := log.NewHelper(log.With(l, "component", "jwtMiddleware"))
	if o.federatedAuthURL != "" {
		logger.Infof("federated authentication enabled, using URL: %s", o.federatedAuthURL)
	}

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			if header, ok := transport.FromServerContext(ctx); ok {
				auths := strings.SplitN(header.RequestHeader().Get(authorizationKey), " ", 2)
				if len(auths) != 2 || !strings.EqualFold(auths[0], bearerWord) {
					return nil, ErrMissingJwtToken
				}
				jwtToken := auths[1]
				var (
					tokenInfo *jwt.Token
					err       error
				)

				tokenProviderLen := len(o.tokenProviders)
				for idx, provider := range o.tokenProviders {
					tokenInfo, err = runProviderValidator(provider, jwtToken)

					// Check if it's the last provider and still failed
					if err != nil {
						// A well-formed, correctly-signed Chainloop token that has simply
						// expired must surface as an expiry error. Trying the remaining
						// providers or falling back to the federated path would only mask
						// the real reason (e.g. "no issuers configured"), leaving the user
						// with a misleading message instead of "token has expired".
						//
						// runProviderValidator returns the ErrTokenExpired sentinel directly,
						// so we compare by identity. We intentionally avoid errors.Is here:
						// kratos errors compare only Code and Reason, so every 401/UNAUTHORIZED
						// error (e.g. an invalid signature) would wrongly match ErrTokenExpired.
						if err == ErrTokenExpired { //nolint:errorlint // sentinel identity, see comment above
							return nil, ErrTokenExpired
						}

						if idx < tokenProviderLen-1 {
							continue
						}

						// If federated verification is enabled, we try to get the information remotely
						if o.federatedAuthURL != "" {
							// The org name might come from the header, it's optional and used to explicitly authenticate against it
							orgName, err := entities.GetOrganizationNameFromHeader(ctx)
							if err != nil {
								return nil, fmt.Errorf("error getting organization name: %w", err)
							}

							logger.Infof("calling federated provider, orgName: %s", orgName)
							claims, err := callFederatedProvider(ctx, o.federatedAuthURL, jwtToken, orgName, o.claimsCache)
							if err != nil {
								// if we receive an error from upstream we want to expose it to the user, for example if the federated provider
								// is saying that the token is invalid
								var federatedErr *FederatedAuthError
								if errors.As(err, &federatedErr) {
									// extract the underlying error message
									return nil, v1.ErrorFederatedAuthErrorUnauthorized("%s", federatedErr.Message)
								}

								// log the error and return a generic error message by default
								logger.Errorw("msg", "error calling federated provider", "error", err)
								return nil, errors.New("couldn't authorize using the provided token")
							}

							ctx = newJWTAuthContext(ctx, JWTAuthContext{
								Claims:      claims,
								ProviderKey: FederatedProviderKey,
								Token:       jwtToken,
							})

							return handler(ctx, req)
						}

						return nil, fmt.Errorf("couldn't match JWT provider: %w", err)
					}

					// When reached this point, one match has happened meaning the auth context
					// can continue.
					ctx := newJWTAuthContext(ctx, JWTAuthContext{
						Claims:      tokenInfo.Claims,
						ProviderKey: provider.providerKey,
						Token:       jwtToken,
					})

					//nolint:staticcheck
					return handler(ctx, req)
				}
			}

			return nil, ErrWrongContext
		}
	}
}

// federatedAuthTimeout bounds the outbound token-verification request so a
// half-open upstream (accepts the connection but never responds) cannot pin the
// handler goroutine and its socket indefinitely (PFM-8809).
const federatedAuthTimeout = 5 * time.Second

// federatedAuthClient is reused across calls to preserve connection pooling. Its
// Timeout is a backstop in addition to the request context threaded into each
// call, so the outbound request is bounded even if the context carries no deadline.
var federatedAuthClient = &http.Client{Timeout: federatedAuthTimeout}

// callFederatedProvider calls the federated provider to verify the token
// it returns the claims of the token if the token is valid and verified
func callFederatedProvider(ctx context.Context, verifyURL string, jwtToken, orgName string, claimsCache cache.Cache[*jwt.MapClaims]) (*jwt.MapClaims, error) {
	cacheKey := fmt.Sprintf("%s:%s", jwtToken, orgName)
	if claims, ok, _ := claimsCache.Get(ctx, cacheKey); ok {
		return claims, nil
	}

	reqBody := &bytes.Buffer{}
	err := json.NewEncoder(reqBody).Encode(map[string]string{
		"token":    jwtToken,
		"org_name": orgName,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := federatedAuthClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var response struct {
		IssuerURL  string `json:"issuerUrl"`
		Repository string `json:"repository"`
		OrgID      string `json:"orgId"`
		OrgName    string `json:"orgName"`
		// error message
		Message   string `json:"message"`
		ErrorCode int    `json:"code"`
	}

	if err := json.Unmarshal(respBody, &response); err != nil {
		return nil, fmt.Errorf("failed to parse response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, newFederatedAuthError(resp.StatusCode, response.ErrorCode, response.Message)
	}

	claims := &jwt.MapClaims{
		"iss":        response.IssuerURL,
		"repository": response.Repository,
		"orgId":      response.OrgID,
		"orgName":    response.OrgName,
	}

	_ = claimsCache.Set(ctx, cacheKey, claims)

	return claims, nil
}

// runProviderValidator runs the token parser for the given provider. Main logic of the code is taken from:
// https://github.com/go-kratos/kratos/blob/d0d5761f9ca89271231f23e1aad452362c3c09f9/middleware/auth/jwt/jwt.go#L86
// The main differences are:
//   - Always tries to parse with claims. The code is the one in charge of populating empty claims if not passed.
//   - Given a custom providerOption, if the token is valid and verified it tries to match its audience with any included
//     on such provider to check the token is expected by at least one provider.
//
// The information return by the function is the actual decoded jwt.Token ready to be operated with.
func runProviderValidator(provider providerOption, jwtToken string) (*jwt.Token, error) {
	if provider.keyFunc == nil {
		return nil, ErrMissingKeyFunc
	}

	if provider.verifyAudienceFunc == nil {
		return nil, ErrMissingVerifyAudienceFunc
	}

	var (
		tokenInfo  *jwt.Token
		err        error
		claimsFunc = func() jwt.Claims { return jwt.MapClaims{} }
	)
	if provider.claims != nil {
		claimsFunc = provider.claims
	}

	tokenInfo, err = jwt.ParseWithClaims(jwtToken, claimsFunc(), provider.keyFunc)

	if err != nil {
		switch {
		case errors.Is(err, jwt.ErrTokenMalformed):
			return nil, ErrTokenInvalid
		case errors.Is(err, jwt.ErrTokenExpired), errors.Is(err, jwt.ErrTokenNotValidYet):
			return nil, ErrTokenExpired
		default:
			return nil, errorsAPI.Unauthorized(reason, err.Error())
		}
	}
	if !tokenInfo.Valid {
		return nil, ErrTokenInvalid
	}
	if tokenInfo.Method != provider.signingMethod {
		return nil, ErrUnSupportSigningMethod
	}

	// Once the token is valid and verified, let's check for its audience. If the token's audience matches
	// the one on the provider, we return the token information meaning there is a match and that we can continue.
	// On the other hand if the verification fails, we continue with the list of the providers if any, otherwise we fail.
	if provider.verifyAudienceFunc(tokenInfo) {
		return tokenInfo, nil
	}

	return nil, errors.New("unexpected token, invalid audience")
}

// newJWTAuthContext put auth info into context
func newJWTAuthContext(ctx context.Context, authContext JWTAuthContext) context.Context {
	return context.WithValue(ctx, authzContextKey{}, authContext)
}

// FromJWTAuthContext extract JWTAuthContext from context
func FromJWTAuthContext(ctx context.Context) (authContext JWTAuthContext, ok bool) {
	authContext, ok = ctx.Value(authzContextKey{}).(JWTAuthContext)
	return
}

// claimsHaveAudience reports whether the JWT claims include the expected
// audience. It replaces the Claims.VerifyAudience helper that golang-jwt
// removed in v5.
func claimsHaveAudience(claims jwt.Claims, expected string) bool {
	audiences, err := claims.GetAudience()
	if err != nil {
		return false
	}

	for _, aud := range audiences {
		if aud == expected {
			return true
		}
	}

	return false
}
