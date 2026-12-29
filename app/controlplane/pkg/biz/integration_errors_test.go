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

// TestRegisterAndSave_HidesIntegrationError checks that the details of a failed
// registration go to the logs and not to the user.
func TestRegisterAndSave_HidesIntegrationError(t *testing.T) {
	i := mocks.NewFanOut(t)
	i.On("Describe").Return(&sdk.IntegrationInfo{ID: "my-plugin", RegistrationJSONSchema: []byte("{}")})
	i.On("ValidateRegistrationRequest", mock.Anything).Return(nil).Maybe()
	i.On("Register", mock.Anything, mock.Anything).Return(nil,
		errors.New(`Get "https://hooks.example.com/services/T0/verysecret": internal.svc resolves to 10.1.2.3`))

	var logs bytes.Buffer
	uc := NewIntegrationUseCase(&NewIntegrationUseCaseOpts{Logger: log.NewStdLogger(&logs)})
	_, err := uc.RegisterAndSave(t.Context(), uuid.NewString(), "name", "", i, &structpb.Struct{})

	require.Error(t, err)
	assert.True(t, IsErrValidation(err))
	assert.Contains(t, err.Error(), errMsgIntegrationRegister)
	assert.NotContains(t, err.Error(), "10.1.2.3")
	assert.Contains(t, logs.String(), "10.1.2.3")
	assert.NotContains(t, logs.String(), "verysecret")
}
