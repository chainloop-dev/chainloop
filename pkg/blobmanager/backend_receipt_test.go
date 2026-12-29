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

package backend

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReceiptName(t *testing.T) {
	got, err := ReceiptName("project-a", "deadbeef")
	require.NoError(t, err)
	assert.Equal(t, "receipt-project-project-a-deadbeef", got)

	for _, in := range [][2]string{{"", "deadbeef"}, {"project-a", ""}} {
		_, err := ReceiptName(in[0], in[1])
		assert.Error(t, err)
	}
}
