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

package azureblob

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResourcePath(t *testing.T) {
	const (
		account = "account"
		host    = "https://" + account + ".blob.core.windows.net/artifacts/"
		receipt = "receipt-project-project-a-deadbeef"
	)

	testCases := []struct {
		name     string
		endpoint string
		blob     string
		want     string
	}{
		{name: "artifact", blob: resourceName("deadbeef"), want: host + "sha256:deadbeef"},
		{name: "receipt", blob: receipt, want: host + receipt},
		{name: "receipt in a custom endpoint", endpoint: "blob.example.com", blob: receipt, want: "https://" + account + ".blob.example.com/artifacts/" + receipt},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			b := &Backend{storageAccountName: account, container: "artifacts", endpoint: tc.endpoint}
			assert.Equal(t, tc.want, b.resourcePath(tc.blob))
		})
	}
}
