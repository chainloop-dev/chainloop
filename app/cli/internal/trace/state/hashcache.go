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
	"encoding/json"
	"os"
	"path/filepath"

	tracegit "github.com/chainloop-dev/chainloop/app/cli/internal/trace/git"
)

// worktreeHashCacheFile holds the content hashes of the files of the
// checkout, with the stat of each file when it was hashed. It is a cache for
// the snapshots that the shell hooks take of the working tree, shared by every
// session of the checkout. It is not single-use push data, so WipeTraceDir
// keeps it.
const worktreeHashCacheFile = "worktree-hashes.json"

func (s *Store) worktreeHashCachePath() string {
	return filepath.Join(s.traceDirPath(), worktreeHashCacheFile)
}

// LoadWorktreeHashCache returns the cached file hashes of the checkout. A
// cache that is missing or does not parse gives nil: the next snapshot then
// hashes every file.
func (s *Store) LoadWorktreeHashCache() tracegit.HashCache {
	data, err := os.ReadFile(s.worktreeHashCachePath())
	if err != nil {
		return nil
	}

	var cache tracegit.HashCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil
	}

	return cache
}

// SaveWorktreeHashCache replaces the cached file hashes of the checkout. The
// write is atomic, so hooks that run at the same time read a whole cache: the
// last write wins, and a lost one only costs a hash again.
func (s *Store) SaveWorktreeHashCache(cache tracegit.HashCache) error {
	return writeJSONAtomic(s.worktreeHashCachePath(), cache)
}
