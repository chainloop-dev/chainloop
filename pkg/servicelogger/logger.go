//
// Copyright 2023-2026 The Chainloop Authors.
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

package servicelogger

import (
	"context"
	"io"
	"net/http"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/getsentry/sentry-go"
	zap_plugin "github.com/go-kratos/kratos/contrib/log/zap/v2"
	errors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/log"
)

const Dev = "dev"

const (
	// MaskedErrReason is the reason of the error that LogAndMaskErr returns
	MaskedErrReason = "internal error"
	// maskedErrMessage is the generic message that LogAndMaskErr returns to the client
	maskedErrMessage = "server error"
)

func InitZapLogger(env string) (log.Logger, error) {
	var err error

	cfg := zap.NewProductionConfig()
	if env == Dev {
		cfg = zap.NewDevelopmentConfig()
	}
	cfg.EncoderConfig.MessageKey = zapcore.OmitKey

	zapLogger, err := cfg.Build(zap.WithCaller(false))
	if err != nil {
		return nil, err
	}

	defer func() {
		err = zapLogger.Sync() // flushes buffer, if any
	}()

	return log.With(zap_plugin.NewLogger(zapLogger)), nil
}

// LogAndMaskErr records an error but masks it with a generic one
// to avoid leaking sensitive information.
// The error is reported on the Sentry hub of ctx when the request has one, so it carries
// the scope of its own request, and on the global hub otherwise.
func LogAndMaskErr(ctx context.Context, in error, logger *log.Helper) error {
	LogAndReportErr(ctx, in, logger)
	return errors.InternalServer(MaskedErrReason, maskedErrMessage)
}

// LogAndReportErr records an error on the Sentry hub of ctx, as LogAndMaskErr does,
// for a caller that sends its own error to the client
func LogAndReportErr(ctx context.Context, in error, logger *log.Helper) {
	if logger != nil {
		logger.Error(in)
	}

	SentryHub(ctx).CaptureException(in)
}

// IsMasked reports whether err is, or wraps, the error that LogAndMaskErr returns.
// The original error of a masked error was already logged and reported, so
// a caller that handles it again must not mask and report it a second time.
func IsMasked(err error) bool {
	var e *errors.Error
	if !errors.As(err, &e) {
		return false
	}

	return e.Code == http.StatusInternalServerError && e.Reason == MaskedErrReason && e.Message == maskedErrMessage
}

// SentryHub returns the Sentry hub of the request in ctx, or the global hub when ctx has none
func SentryHub(ctx context.Context) *sentry.Hub {
	if hub := sentry.GetHubFromContext(ctx); hub != nil {
		return hub
	}

	return sentry.CurrentHub()
}

// ScopedHelper returns a new helper with information about the current component
func ScopedHelper(logger log.Logger, scope string) *log.Helper {
	if logger == nil {
		logger = log.NewStdLogger(io.Discard)
	}

	return log.NewHelper(log.With(logger, "component", scope))
}

func EmptyLogger() *log.Helper {
	return log.NewHelper(log.NewStdLogger(io.Discard))
}
