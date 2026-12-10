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

// Package sentrycontext gives each request of a service its own Sentry hub.
// The scope of the hub is the scope of the request only, and its trace ID is
// the OpenTelemetry trace ID of the request. Thus the Sentry events of one
// request, also the events of different services, share one trace in Sentry.
package sentrycontext

import (
	"context"

	"github.com/getsentry/sentry-go"
	"github.com/go-kratos/kratos/v2/middleware"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
)

// ScopeFunc adds the information of a request to its Sentry scope. req is nil for a streaming request.
type ScopeFunc func(ctx context.Context, scope *sentry.Scope, req any)

// NewHub returns a clone of the current hub for one request. When ctx holds a
// valid OpenTelemetry span, the trace ID and the span ID of the Sentry events
// of the hub are the IDs of that span.
func NewHub(ctx context.Context) *sentry.Hub {
	hub := sentry.CurrentHub().Clone()

	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		hub.Scope().SetPropagationContext(sentry.PropagationContext{
			TraceID: sentry.TraceID(sc.TraceID()),
			SpanID:  sentry.SpanID(sc.SpanID()),
		})
	}

	return hub
}

// WithHub returns a copy of ctx that holds a new hub for the request (see NewHub)
func WithHub(ctx context.Context) context.Context {
	return sentry.SetHubOnContext(ctx, NewHub(ctx))
}

// NewSentryHub is a middleware that gives each unary request its own hub.
// Put it after the OpenTelemetry instrumentation, so that the span of the
// request is on ctx.
func NewSentryHub() middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			return handler(WithHub(ctx), req)
		}
	}
}

// ConfigureScope is a middleware that adds the information of a unary request
// to the scope of its hub. When ctx has no hub, it adds one.
func ConfigureScope(configure ScopeFunc) middleware.Middleware {
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			hub := sentry.GetHubFromContext(ctx)
			if hub == nil {
				hub = NewHub(ctx)
				ctx = sentry.SetHubOnContext(ctx, hub)
			}

			configure(ctx, hub.Scope(), req)
			return handler(ctx, req)
		}
	}
}

// StreamServerInterceptor gives each streaming request its own hub. When
// configure is not nil, it adds the information of the request to the scope
// of the hub. Put it after the interceptors that configure needs, such as
// authentication.
func StreamServerInterceptor(configure ScopeFunc) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx := ss.Context()
		hub := NewHub(ctx)
		ctx = sentry.SetHubOnContext(ctx, hub)

		if configure != nil {
			configure(ctx, hub.Scope(), nil)
		}

		return handler(srv, &serverStream{ServerStream: ss, ctx: ctx})
	}
}

// serverStream is a grpc.ServerStream with another context
type serverStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStream) Context() context.Context { return s.ctx }
