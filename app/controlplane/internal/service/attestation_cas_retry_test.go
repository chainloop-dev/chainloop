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

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRetryCASUpload(t *testing.T) {
	// The error that the CAS client gives when the storage refuses the credentials of the backend
	storageDenied := fmt.Errorf("failed to upload content: %w", status.Error(codes.FailedPrecondition, "the CAS backend can't access its storage"))
	casInternal := fmt.Errorf("failed to upload content: %w", status.Error(codes.Internal, "server error"))

	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	testCases := []struct {
		name string
		ctx  context.Context
		// errs are the results of the uploads, in sequence. The last one repeats.
		errs         []error
		wantErr      error
		wantCtxErr   error
		wantAttempts int
		wantNotified int
		// wantGaveUp is true when the final error of the upload must be given to giveUp
		wantGaveUp bool
	}{
		{
			name:         "upload succeeds",
			ctx:          context.Background(),
			errs:         []error{nil},
			wantAttempts: 1,
		},
		{
			name:         "transient error is retried until the upload succeeds",
			ctx:          context.Background(),
			errs:         []error{casInternal, casInternal, nil},
			wantAttempts: 3,
			wantNotified: 2,
		},
		{
			name:         "transient error is retried until the retries end",
			ctx:          context.Background(),
			errs:         []error{casInternal},
			wantErr:      casInternal,
			wantAttempts: 4,
			wantGaveUp:   true,
			wantNotified: 3,
		},
		{
			name:         "client error is not retried",
			ctx:          context.Background(),
			errs:         []error{storageDenied},
			wantErr:      storageDenied,
			wantAttempts: 1,
			wantGaveUp:   true,
		},
		{
			// The error tells that the request ended, and the cause of the last attempt
			name:         "retries stop when the request ends",
			ctx:          canceled,
			errs:         []error{casInternal},
			wantErr:      casInternal,
			wantCtxErr:   context.Canceled,
			wantAttempts: 1,
			wantGaveUp:   true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts, notified int
			var gaveUp []error
			upload := func() error {
				err := tc.errs[min(attempts, len(tc.errs)-1)]
				attempts++
				return err
			}
			notify := func(error, time.Duration) { notified++ }
			giveUp := func(err error) { gaveUp = append(gaveUp, err) }

			err := retryCASUpload(tc.ctx, backoff.WithMaxRetries(&backoff.ZeroBackOff{}, 3), upload, notify, giveUp)

			if tc.wantErr != nil {
				assert.True(t, errors.Is(err, tc.wantErr), "got error %v", err)
				if tc.wantCtxErr != nil {
					assert.True(t, errors.Is(err, tc.wantCtxErr), "got error %v", err)
				}
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.wantAttempts, attempts)
			assert.Equal(t, tc.wantNotified, notified)
			if tc.wantGaveUp {
				assert.Equal(t, []error{err}, gaveUp, "the final error must be given to giveUp once")
			} else {
				assert.Empty(t, gaveUp)
			}
		})
	}
}
