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
	"testing"

	"github.com/go-kratos/kratos/v2/transport"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/metadata"
)

var _ transport.Transporter = (*testingTransport)(nil)

type testingTransport struct {
	kind      transport.Kind
	endpoint  string
	operation string
}

func (tr *testingTransport) Kind() transport.Kind {
	return tr.kind
}

func (tr *testingTransport) Endpoint() string {
	return tr.endpoint
}

func (tr *testingTransport) Operation() string {
	return tr.operation
}

func (tr *testingTransport) RequestHeader() transport.Header {
	return nil
}

func (tr *testingTransport) ReplyHeader() transport.Header {
	return nil
}

func TestRequestContext(t *testing.T) {
	ctx := context.Background()
	req := "request"

	t.Run("with transport info", func(t *testing.T) {
		ctx := transport.NewServerContext(ctx, &testingTransport{
			kind:      transport.KindGRPC,
			operation: "TestOperation",
		})
		requestContext := RequestContext(ctx, req)
		assert.NotNil(t, requestContext)
		assert.Equal(t, "grpc", requestContext["protocol"])
		assert.Equal(t, "TestOperation", requestContext["operation"])
	})

	t.Run("without transport info", func(t *testing.T) {
		requestContext := RequestContext(ctx, req)
		assert.NotNil(t, requestContext)
		assert.Equal(t, "", requestContext["protocol"])
		assert.Equal(t, "", requestContext["operation"])
	})

	t.Run("with a valid otel span context", func(t *testing.T) {
		requestContext := RequestContext(contextWithSpan(t), req)
		assert.Equal(t, otelTraceID, requestContext["otel-trace-id"])
		assert.Equal(t, otelSpanID, requestContext["otel-span-id"])
	})

	t.Run("without a valid otel span context", func(t *testing.T) {
		requestContext := RequestContext(context.Background(), req)
		assert.NotContains(t, requestContext, "otel-trace-id")
		assert.NotContains(t, requestContext, "otel-span-id")
	})
}

func TestExtractTracingIDFromMetadata(t *testing.T) {
	t.Run("with tracing headers", func(t *testing.T) {
		md := metadata.New(map[string]string{"X-Request-ID": "request-id"})
		ctx := metadata.NewIncomingContext(context.Background(), md)
		tracingID := extractTracingIDFromMetadata(ctx)
		assert.Equal(t, "request-id", tracingID)
	})

	t.Run("without tracing headers", func(t *testing.T) {
		ctx := context.Background()
		tracingID := extractTracingIDFromMetadata(ctx)
		assert.Equal(t, "", tracingID)
	})
}

func TestExtractArgs(t *testing.T) {
	req := "request"
	args := extractArgs(req)
	assert.Equal(t, "request", args)
}
