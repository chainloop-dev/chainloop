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
	"bytes"
	"errors"
	"testing"

	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1/mocks"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestRegisterAndSave_HidesIntegrationError checks that the text of a plugin
// error, which can hold credentials, reaches neither the user nor the logs.
func TestRegisterAndSave_HidesIntegrationError(t *testing.T) {
	testCases := []struct {
		name         string
		err          string
		wantCategory string
	}{
		{
			name:         "blocked target",
			err:          `Get "https://hooks.example.com/verysecret": blocked outbound request: "internal.svc" resolves to non-public address 10.1.2.3`,
			wantCategory: "blocked_target",
		},
		{
			name:         "text of the remote server",
			err:          "sending an email: 535 rejected AHVzZXIAdmVyeXNlY3JldA== verysecret",
			wantCategory: "other",
		},
		{
			name:         "refused connection",
			err:          "dial tcp 10.1.2.3:25: connect: connection refused",
			wantCategory: "connection_refused",
		},
		{
			name:         "timeout",
			err:          "dial tcp 10.1.2.3:25: i/o timeout",
			wantCategory: "timeout",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			i := mocks.NewFanOut(t)
			i.On("Describe").Return(&sdk.IntegrationInfo{ID: "my-plugin", RegistrationJSONSchema: []byte("{}")})
			i.On("ValidateRegistrationRequest", mock.Anything).Return(nil).Maybe()
			i.On("Register", mock.Anything, mock.Anything).Return(nil, errors.New(tc.err))

			var logs bytes.Buffer
			uc := NewIntegrationUseCase(&NewIntegrationUseCaseOpts{Logger: log.NewStdLogger(&logs)})
			_, err := uc.RegisterAndSave(t.Context(), uuid.NewString(), "name", "", i, &structpb.Struct{})

			require.Error(t, err)
			assert.True(t, IsErrValidation(err))
			assert.Contains(t, err.Error(), errMsgIntegrationRegister)
			assert.Contains(t, logs.String(), "my-plugin")
			assert.Contains(t, logs.String(), "category="+tc.wantCategory)

			for _, secret := range []string{"verysecret", "AHVzZXIAdmVyeXNlY3JldA==", "10.1.2.3", "internal.svc"} {
				assert.NotContains(t, err.Error(), secret)
				assert.NotContains(t, logs.String(), secret)
			}
		})
	}
}

// TestRegisterAndSave_PluginStops checks that a plugin whose process stops during
// the registration, and so has no description anymore, returns a normal error.
func TestRegisterAndSave_PluginStops(t *testing.T) {
	stopped := false
	i := mocks.NewFanOut(t)
	i.On("Describe").Return(func() *sdk.IntegrationInfo {
		if stopped {
			return nil
		}
		return &sdk.IntegrationInfo{ID: "my-plugin", RegistrationJSONSchema: []byte("{}")}
	})
	i.On("Register", mock.Anything, mock.Anything).Run(func(mock.Arguments) { stopped = true }).
		Return(nil, errors.New("connection closed"))

	var logs bytes.Buffer
	uc := NewIntegrationUseCase(&NewIntegrationUseCaseOpts{Logger: log.NewStdLogger(&logs)})
	_, err := uc.RegisterAndSave(t.Context(), uuid.NewString(), "name", "", i, &structpb.Struct{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), errMsgIntegrationRegister)
	assert.Contains(t, logs.String(), "my-plugin")
}
