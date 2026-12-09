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

package prinfo

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactIdentities(t *testing.T) {
	const placeholder = "[REDACTED]"

	testCases := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{
			name: "object author and reviewers",
			in:   `{"schema":"s","data":{"number":"1","author":{"login":"jdoe","type":"User"},"reviewers":[{"login":"a","type":"Bot","requested":false,"review_status":"APPROVED"},{"login":"b","type":"User","requested":true}]}}`,
			want: `{"data":{"author":{"login":"[REDACTED]","type":"User"},"number":"1","reviewers":[{"login":"[REDACTED]","requested":false,"review_status":"APPROVED","type":"Bot"},{"login":"[REDACTED]","requested":true,"type":"User"}]},"schema":"s"}`,
		},
		{
			name: "string author of the older schemas stays a string",
			in:   `{"schema":"s","data":{"author":"jdoe"}}`,
			want: `{"data":{"author":"[REDACTED]"},"schema":"s"}`,
		},
		{
			name: "no author and no reviewers",
			in:   `{"schema":"s","data":{"number":"1"}}`,
			want: `{"data":{"number":"1"},"schema":"s"}`,
		},
		{
			name: "null author and reviewers stay null",
			in:   `{"data":{"author":null,"reviewers":null}}`,
			want: `{"data":{"author":null,"reviewers":null}}`,
		},
		{
			name: "keys in another letter case are redacted, as decoding ignores case",
			in:   `{"Data":{"Author":{"Login":"jdoe","type":"User"},"REVIEWERS":[{"LOGIN":"a","type":"User","requested":true}]}}`,
			want: `{"Data":{"Author":{"Login":"[REDACTED]","type":"User"},"REVIEWERS":[{"LOGIN":"[REDACTED]","requested":true,"type":"User"}]}}`,
		},
		{
			name: "an account without a login gets the placeholder",
			in:   `{"data":{"author":{"type":"User"},"reviewers":[{"type":"User","requested":true}]}}`,
			want: `{"data":{"author":{"login":"[REDACTED]","type":"User"},"reviewers":[{"login":"[REDACTED]","requested":true,"type":"User"}]}}`,
		},
		{name: "invalid JSON", in: `{`, wantErr: true},
		{name: "author of an invalid type", in: `{"data":{"author":1}}`, wantErr: true},
		{name: "reviewers of an invalid type", in: `{"data":{"reviewers":"jdoe"}}`, wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RedactIdentities([]byte(tc.in), placeholder)
			if tc.wantErr {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(got))
		})
	}
}
