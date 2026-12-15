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

package sentrycontext

import (
	"context"
	"fmt"

	"github.com/go-kratos/kratos/v2/middleware/logging"
	"github.com/go-kratos/kratos/v2/transport"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc/metadata"
)

// Sentry tags that identify the organization of the current request.
// Tags make the organization searchable in Sentry. They do not take part in issue grouping.
const (
	TagOrgID   = "org.id"
	TagOrgName = "org.name"
)

// defaultTracingHeaders is a list of headers that are used to extract tracing information.
var defaultTracingHeaders = []string{"X-Request-ID", "X-Correlation-ID", "X-Trace-ID"}

// RequestContext returns the information of the request for its Sentry "Request" context
func RequestContext(ctx context.Context, req any) map[string]any {
	var protocol, operation string

	if info, ok := transport.FromServerContext(ctx); ok {
		protocol = info.Kind().String()
		operation = info.Operation()
	}

	requestContext := map[string]any{
		"protocol":   protocol,
		"operation":  operation,
		"args":       extractArgs(req),
		"request-id": extractTracingIDFromMetadata(ctx),
	}

	// The OpenTelemetry IDs are also the trace ID and span ID of the Sentry events of the
	// request (see NewHub). They are also here, as hex text, to search for the trace in
	// the OTLP backend (Tempo/Jaeger).
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		requestContext["otel-trace-id"] = sc.TraceID().String()
		requestContext["otel-span-id"] = sc.SpanID().String()
	}

	return requestContext
}

// extractTracingIDFromMetadata extracts the tracing ID from the metadata.
func extractTracingIDFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}

	for _, header := range defaultTracingHeaders {
		if val := md.Get(header); len(val) != 0 {
			return val[0]
		}
	}

	return ""
}

// extractArgs returns the string of the req
// Logic extracted from: https://github.com/go-kratos/kratos/blob/f8b97f675b32dfad02edae12d83053c720720b5b/middleware/logging/logging.go#L103
func extractArgs(req any) string {
	if redacter, ok := req.(logging.Redacter); ok {
		return redacter.Redact()
	}
	if stringer, ok := req.(fmt.Stringer); ok {
		return stringer.String()
	}
	return fmt.Sprintf("%+v", req)
}
