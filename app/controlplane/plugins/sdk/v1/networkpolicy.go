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
	"os"
	"strconv"
)

// blockPrivateTargetsEnv carries NetworkPolicy.BlockPrivateTargets from the
// control plane to the plugins that run as a separate process.
const blockPrivateTargetsEnv = "CHAINLOOP_PLUGIN_BLOCK_PRIVATE_TARGETS"

// Env returns the policy as environment variables, in the form of os.Environ,
// for the process of a plugin. See NetworkPolicyFromEnv.
func (p NetworkPolicy) Env() []string {
	return []string{blockPrivateTargetsEnv + "=" + strconv.FormatBool(p.BlockPrivateTargets)}
}

// NetworkPolicyFromEnv returns the policy that the control plane set for the
// current plugin process. A value that is not a boolean enables the
// restrictions, and a missing one keeps the default.
func NetworkPolicyFromEnv() NetworkPolicy {
	v, ok := os.LookupEnv(blockPrivateTargetsEnv)
	if !ok {
		return NetworkPolicy{}
	}

	block, err := strconv.ParseBool(v)

	return NetworkPolicy{BlockPrivateTargets: block || err != nil}
}
