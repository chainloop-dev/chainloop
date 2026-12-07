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

package action

import (
	"testing"

	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/stretchr/testify/assert"
)

func TestCheckRenamed(t *testing.T) {
	newName := "new-name"

	testCases := []struct {
		name     string
		newName  *string
		response *pb.OrgItem
		wantErr  string
	}{
		{name: "no rename requested", response: &pb.OrgItem{Name: "old-name"}},
		{name: "the control plane renamed the organization", newName: &newName, response: &pb.OrgItem{Name: newName}},
		{
			name:     "an older control plane ignores the new name",
			newName:  &newName,
			response: &pb.OrgItem{Name: "old-name"},
			wantErr:  "the control plane does not support renaming organizations",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkRenamed(tc.newName, tc.response)
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}

			assert.EqualError(t, err, tc.wantErr)
		})
	}
}
