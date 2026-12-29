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

package biz

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	backend "github.com/chainloop-dev/chainloop/pkg/blobmanager"
	"github.com/chainloop-dev/chainloop/pkg/credentials"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubCASBackendRepo struct {
	CASBackendRepo
	backend     *CASBackend
	storedError *string
}

func (r *stubCASBackendRepo) FindByID(context.Context, uuid.UUID) (*CASBackend, error) {
	return r.backend, nil
}

func (r *stubCASBackendRepo) UpdateValidationStatus(_ context.Context, _ uuid.UUID, _ CASBackendValidationStatus, validationError *string) error {
	r.storedError = validationError
	return nil
}

type stubCredentials struct{ credentials.ReaderWriter }

func (stubCredentials) ReadCredentials(context.Context, string, any) error { return nil }

type failingProvider struct {
	backend.Provider
	err error
}

func (p failingProvider) ValidateAndExtractCredentials(string, []byte) (any, error) {
	return nil, p.err
}

// TestPerformValidation_AuditEventHidesManagedError checks that the audit event
// of a managed backend has no storage details, while the DB keeps the real error.
func TestPerformValidation_AuditEventHidesManagedError(t *testing.T) {
	const providerID = "AWS-S3-ACCESS-POINT"
	realErr := errors.New(`location "arn:aws:s3:us-east-1:123456789012:accesspoint/real" does not match`)

	tests := []struct {
		name    string
		managed bool
		want    string
	}{
		{name: "managed", managed: true, want: CASBackendManagedValidationErrorDisplay},
		{name: "non-managed", managed: false, want: realErr.Error()},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubCASBackendRepo{backend: &CASBackend{
				ID: uuid.New(), OrganizationID: uuid.New(), Name: "backend", Provider: providerID,
				Managed: tc.managed, ValidationStatus: CASBackendValidationOK,
			}}
			auditorUC, publisher := newRecordingAuditor()
			uc, err := NewCASBackendUseCase(repo, stubCredentials{},
				backend.Providers{providerID: failingProvider{err: realErr}}, nil, auditorUC, nil)
			require.NoError(t, err)

			require.NoError(t, uc.PerformValidation(t.Context(), repo.backend.ID.String()))

			require.NotNil(t, repo.storedError)
			assert.Equal(t, realErr.Error(), *repo.storedError)

			require.Len(t, publisher.published, 1)
			var info struct {
				StatusError string `json:"status_error"`
			}
			require.NoError(t, json.Unmarshal(publisher.published[0].Data.Info, &info))
			assert.Equal(t, tc.want, info.StatusError)
		})
	}
}
