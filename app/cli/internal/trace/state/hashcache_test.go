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

package state

import (
	"os"
	"testing"

	tracegit "github.com/chainloop-dev/chainloop/app/cli/internal/trace/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorktreeHashCache(t *testing.T) {
	cache := tracegit.HashCache{
		"a.txt":     {Size: 2, ModTime: 10, ChangeTime: 11, Inode: 12, Hash: "h1"},
		"sub/b.txt": {Size: 3, ModTime: 20, Hash: "h2"},
	}

	testCases := []struct {
		name  string
		setup func(t *testing.T, store *Store)
		want  tracegit.HashCache
	}{
		{
			name: "a store without a cache gives an empty one",
			want: nil,
		},
		{
			name: "a saved cache loads back",
			setup: func(t *testing.T, store *Store) {
				require.NoError(t, store.SaveWorktreeHashCache(cache))
			},
			want: cache,
		},
		{
			name: "a cache that does not parse is ignored",
			setup: func(t *testing.T, store *Store) {
				require.NoError(t, os.MkdirAll(store.traceDirPath(), 0o755))
				require.NoError(t, os.WriteFile(store.worktreeHashCachePath(), []byte("{not json"), 0o600))
			},
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewGitStore(t.TempDir())
			if tc.setup != nil {
				tc.setup(t, store)
			}

			assert.Equal(t, tc.want, store.LoadWorktreeHashCache())
		})
	}
}

// The cache is not single-use data of one push: a push keeps it.
func TestWorktreeHashCache_SurvivesWipe(t *testing.T) {
	store := NewGitStore(t.TempDir())
	cache := tracegit.HashCache{"a.txt": {Size: 1, Hash: "h"}}
	require.NoError(t, store.SaveWorktreeHashCache(cache))

	require.NoError(t, store.WipeTraceDir())

	assert.Equal(t, cache, store.LoadWorktreeHashCache())
}
