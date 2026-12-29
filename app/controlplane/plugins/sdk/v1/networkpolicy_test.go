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

package sdk

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNetworkPolicyFromEnv(t *testing.T) {
	assert.Equal(t, NetworkPolicy{}, NetworkPolicyFromEnv())

	for _, want := range []NetworkPolicy{{}, {BlockPrivateTargets: true}} {
		for _, e := range want.Env() {
			k, v, ok := strings.Cut(e, "=")
			require.True(t, ok)
			t.Setenv(k, v)
		}
		assert.Equal(t, want, NetworkPolicyFromEnv())
	}

	t.Setenv(blockPrivateTargetsEnv, "not-a-bool")
	assert.True(t, NetworkPolicyFromEnv().BlockPrivateTargets)
}
