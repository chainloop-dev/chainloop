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

package sentrycontext

import (
	"context"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
)

const (
	otelTraceID = "36b9df80c3e0c37e920caef35fa6eca0"
	otelSpanID  = "a1b2c3d4e5f60718"
	testOrgID   = "org-a"
)

// contextWithSpan returns a context that holds a valid OTel span context
func contextWithSpan(t *testing.T) context.Context {
	t.Helper()

	traceID, err := trace.TraceIDFromHex(otelTraceID)
	require.NoError(t, err)
	spanID, err := trace.SpanIDFromHex(otelSpanID)
	require.NoError(t, err)

	sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID})
	return trace.ContextWithSpanContext(context.Background(), sc)
}

// eventFromHub returns the event that the scope of the hub in ctx gives
func eventFromHub(ctx context.Context, t *testing.T) *sentry.Event {
	t.Helper()

	hub := sentry.GetHubFromContext(ctx)
	require.NotNil(t, hub, "the context must hold a Sentry hub")
	return hub.Scope().ApplyToEvent(sentry.NewEvent(), nil, nil)
}

func TestNewHubTraceID(t *testing.T) {
	testCases := []struct {
		name        string
		ctx         context.Context
		wantTraceID string
		wantSpanID  string
	}{
		{
			name:        "request with an OTel span uses its trace ID",
			ctx:         contextWithSpan(t),
			wantTraceID: otelTraceID,
			wantSpanID:  otelSpanID,
		},
		{
			name: "request without an OTel span keeps a Sentry trace ID",
			ctx:  context.Background(),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			event := eventFromHub(WithHub(tc.ctx), t)

			traceCtx := event.Contexts["trace"]
			require.NotNil(t, traceCtx)
			traceID, ok := traceCtx["trace_id"].(sentry.TraceID)
			require.True(t, ok, "the trace context must hold a trace ID")

			if tc.wantTraceID == "" {
				assert.NotEqual(t, otelTraceID, traceID.String())
				assert.NotEqual(t, sentry.TraceID{}, traceID)
				return
			}

			assert.Equal(t, tc.wantTraceID, traceID.String())
			spanID, ok := traceCtx["span_id"].(sentry.SpanID)
			require.True(t, ok, "the trace context must hold a span ID")
			assert.Equal(t, tc.wantSpanID, spanID.String())
		})
	}
}

func TestWithHubDoesNotChangeTheGlobalScope(t *testing.T) {
	ctx := WithHub(context.Background())
	sentry.GetHubFromContext(ctx).Scope().SetTag(TagOrgID, testOrgID)

	global := sentry.CurrentHub().Scope().ApplyToEvent(sentry.NewEvent(), nil, nil)
	assert.Empty(t, global.Tags)
}

func TestNewSentryHub(t *testing.T) {
	var gotCtx context.Context
	handler := func(ctx context.Context, _ any) (any, error) {
		gotCtx = ctx
		return nil, nil
	}

	_, err := NewSentryHub()(handler)(contextWithSpan(t), "request")
	require.NoError(t, err)

	traceID, ok := eventFromHub(gotCtx, t).Contexts["trace"]["trace_id"].(sentry.TraceID)
	require.True(t, ok)
	assert.Equal(t, otelTraceID, traceID.String())
}

// testServerStream is a grpc.ServerStream that only gives its context
type testServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *testServerStream) Context() context.Context { return s.ctx }

func TestStreamServerInterceptor(t *testing.T) {
	testCases := []struct {
		name      string
		configure ScopeFunc
		wantTags  map[string]string
	}{
		{
			name:     "without a scope function",
			wantTags: map[string]string{},
		},
		{
			name: "with a scope function",
			configure: func(_ context.Context, scope *sentry.Scope, _ any) {
				scope.SetTag(TagOrgID, testOrgID)
			},
			wantTags: map[string]string{TagOrgID: testOrgID},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCtx context.Context
			handler := func(_ any, ss grpc.ServerStream) error {
				gotCtx = ss.Context()
				return nil
			}

			interceptor := StreamServerInterceptor(tc.configure)
			err := interceptor(nil, &testServerStream{ctx: contextWithSpan(t)}, &grpc.StreamServerInfo{}, handler)
			require.NoError(t, err)

			event := eventFromHub(gotCtx, t)
			assert.Equal(t, tc.wantTags, event.Tags)
			traceID, ok := event.Contexts["trace"]["trace_id"].(sentry.TraceID)
			require.True(t, ok)
			assert.Equal(t, otelTraceID, traceID.String())
		})
	}
}

func TestConfigureScope(t *testing.T) {
	configure := func(_ context.Context, scope *sentry.Scope, _ any) {
		scope.SetTag(TagOrgID, testOrgID)
	}

	testCases := []struct {
		name     string
		ctx      context.Context
		wantTags map[string]string
	}{
		{
			name:     "request with a hub",
			ctx:      WithHub(context.Background()),
			wantTags: map[string]string{TagOrgID: testOrgID},
		},
		{
			name:     "request without a hub gets one",
			ctx:      context.Background(),
			wantTags: map[string]string{TagOrgID: testOrgID},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCtx context.Context
			handler := func(ctx context.Context, _ any) (any, error) {
				gotCtx = ctx
				return nil, nil
			}

			_, err := ConfigureScope(configure)(handler)(tc.ctx, "request")
			require.NoError(t, err)
			assert.Equal(t, tc.wantTags, eventFromHub(gotCtx, t).Tags)
			assert.Empty(t, sentry.CurrentHub().Scope().ApplyToEvent(sentry.NewEvent(), nil, nil).Tags, "the global scope must not change")
		})
	}
}
