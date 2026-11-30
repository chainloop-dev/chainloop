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

package git

import (
	iofs "io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-billy/v6"
	"github.com/go-git/go-billy/v6/osfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0755))
	require.NoError(t, os.WriteFile(p, []byte(content), 0600))
}

// snapshot takes a snapshot of root with the given cache and cutoff.
func snapshot(t *testing.T, root string, cache HashCache, cutoff time.Time) (map[string]string, HashCache) {
	t.Helper()
	hashes, next, err := snapshotWorktree(osfs.New(root), root, cache, cutoff)
	require.NoError(t, err)

	return hashes, next
}

// recordingFS records each path that the ignore rules are read from.
type recordingFS struct {
	billy.Filesystem
	paths []string
}

func (r *recordingFS) Open(name string) (billy.File, error) {
	r.paths = append(r.paths, filepath.ToSlash(name))
	return r.Filesystem.Open(name)
}

func (r *recordingFS) ReadDir(name string) ([]iofs.DirEntry, error) {
	r.paths = append(r.paths, filepath.ToSlash(name))
	return r.Filesystem.ReadDir(name)
}

// A folder that an ancestor's .gitignore excludes is never read: git does
// not read below an excluded folder, and nothing there can change what the
// snapshot holds. Reading it anyway made the snapshot of a checkout with
// node_modules or nested worktrees in it many times slower.
func TestSnapshotWorktree_DoesNotReadBelowExcludedFolders(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".gitignore", "**/node_modules/\n")
	writeTestFile(t, root, "a/node_modules/pkg/.gitignore", "!*\n")
	writeTestFile(t, root, "a/node_modules/pkg/index.js", "module.exports = 1\n")
	writeTestFile(t, root, "a/main.go", "package a\n")
	writeTestFile(t, root, "zz/.gitignore", "*.log\n")
	writeTestFile(t, root, "zz/build.log", "log\n")
	writeTestFile(t, root, "zz/main.go", "package zz\n")

	rec := &recordingFS{Filesystem: osfs.New(root)}
	hashes, _, err := snapshotWorktree(rec, root, nil, time.Now())
	require.NoError(t, err)

	assert.Contains(t, hashes, "a/main.go")
	assert.Contains(t, hashes, "zz/main.go")
	assert.NotContains(t, hashes, "zz/build.log", "the rules of a nested .gitignore apply")
	assert.NotContains(t, hashes, "a/node_modules/pkg/index.js", "a rule below an excluded folder cannot include a file again")

	require.NotEmpty(t, rec.paths, "the ignore rules are read through the given file system")
	for _, p := range rec.paths {
		assert.NotContains(t, p, "node_modules", "nothing below an excluded folder is read")
	}
}

// Rules of a nested .gitignore apply to its own folder only.
func TestSnapshotWorktree_NestedRulesAreScoped(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "sub/.gitignore", "*.tmp\n")
	writeTestFile(t, root, "sub/x.tmp", "tmp\n")
	writeTestFile(t, root, "other/x.tmp", "tmp\n")

	hashes, _ := snapshot(t, root, nil, time.Now())

	assert.NotContains(t, hashes, "sub/x.tmp")
	assert.Contains(t, hashes, "other/x.tmp")
}

func TestSnapshotWorktreeCached(t *testing.T) {
	const sentinel = "hash-from-the-cache"
	// A cutoff in the future lets the snapshot cache every file. The racy
	// case sets one in the past.
	future := time.Now().Add(time.Hour)

	testCases := []struct {
		name string
		// change runs between the snapshot that fills the cache and the one
		// that reads it.
		change func(t *testing.T, root string)
		// wantSentinel is whether the second snapshot takes the hash of
		// a.txt from the cache.
		wantSentinel bool
		wantMissing  bool
	}{
		{
			name:         "a file with the same stat takes its hash from the cache",
			change:       func(*testing.T, string) {},
			wantSentinel: true,
		},
		{
			name: "a file with a new size is hashed again",
			change: func(t *testing.T, root string) {
				writeTestFile(t, root, "a.txt", "a longer content\n")
			},
		},
		{
			name: "a file with the same size and a new modification time is hashed again",
			change: func(t *testing.T, root string) {
				writeTestFile(t, root, "a.txt", "b\n")
				later := time.Now().Add(time.Minute)
				require.NoError(t, os.Chtimes(filepath.Join(root, "a.txt"), later, later))
			},
		},
		{
			name: "a deleted file is not in the snapshot",
			change: func(t *testing.T, root string) {
				require.NoError(t, os.Remove(filepath.Join(root, "a.txt")))
			},
			wantMissing: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "a.txt", "a\n")
			writeTestFile(t, root, "b.txt", "b\n")

			_, cache := snapshot(t, root, nil, future)
			require.Contains(t, cache, "a.txt")
			entry := cache["a.txt"]
			entry.Hash = sentinel
			cache["a.txt"] = entry

			tc.change(t, root)

			hashes, next := snapshot(t, root, cache, future)
			uncached, _ := snapshot(t, root, nil, future)

			switch {
			case tc.wantMissing:
				assert.NotContains(t, hashes, "a.txt")
				assert.NotContains(t, next, "a.txt", "a deleted file leaves the cache")
			case tc.wantSentinel:
				assert.Equal(t, sentinel, hashes["a.txt"])
			default:
				assert.Equal(t, uncached["a.txt"], hashes["a.txt"])
				assert.Equal(t, uncached["a.txt"], next["a.txt"].Hash)
			}
			assert.Equal(t, uncached["b.txt"], hashes["b.txt"])
		})
	}
}

// A file whose stat is not older than the cutoff can still change within the
// resolution of its timestamps without a change of its stat. Its hash is not
// cached, so the next snapshot reads it again.
func TestSnapshotWorktreeCached_DoesNotCacheRecentFiles(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "a.txt", "a\n")

	hashes, cache := snapshot(t, root, nil, time.Now().Add(-time.Hour))

	assert.Contains(t, hashes, "a.txt")
	assert.NotContains(t, cache, "a.txt")
}

// A cache entry whose stat is not older than the cutoff is not trusted, even
// when the stat matches: the file can have changed within the resolution of
// its timestamps.
func TestSnapshotWorktreeCached_DoesNotReadRecentEntries(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "a.txt", "a\n")

	_, cache := snapshot(t, root, nil, time.Now().Add(time.Hour))
	require.Contains(t, cache, "a.txt")
	entry := cache["a.txt"]
	entry.Hash = "hash-from-the-cache"
	cache["a.txt"] = entry

	hashes, _ := snapshot(t, root, cache, time.Now().Add(-time.Hour))
	uncached, _ := snapshot(t, root, nil, time.Now())

	assert.Equal(t, uncached["a.txt"], hashes["a.txt"])
}

// A file that the index tracks is part of the working tree even below a
// folder that a later .gitignore rule excludes, as for git status. Edits of it
// are attributed.
func TestSnapshotWorktree_TrackedFilesBelowExcludedFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}
	root := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}
	run("init", "-b", "main")
	run("config", "user.email", "t@t.com")
	run("config", "user.name", "t")

	writeTestFile(t, root, "vendor/tracked.go", "package vendor\n")
	writeTestFile(t, root, "vendor/sub/tracked.go", "package sub\n")
	run("add", ".")
	run("commit", "-m", "init")
	// The folder is ignored after its files were committed.
	writeTestFile(t, root, ".gitignore", "vendor/\nbuild/\n")
	writeTestFile(t, root, "vendor/untracked.go", "package vendor\n")
	writeTestFile(t, root, "build/out.bin", "artifact\n")

	rec := &recordingFS{Filesystem: osfs.New(root)}
	hashes, _, err := snapshotWorktree(rec, root, nil, time.Now())
	require.NoError(t, err)

	assert.Contains(t, hashes, "vendor/tracked.go")
	assert.Contains(t, hashes, "vendor/sub/tracked.go")
	assert.NotContains(t, hashes, "vendor/untracked.go")
	assert.NotContains(t, hashes, "build/out.bin")
	for _, p := range rec.paths {
		assert.NotContains(t, p, "vendor", "no ignore rules are read below an excluded folder")
	}
}

// A snapshot that takes its hashes from the cache holds what a snapshot
// without a cache holds.
func TestSnapshotWorktreeCached_MatchesUncachedSnapshot(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".gitignore", "ignored.txt\nbuild/\n")
	writeTestFile(t, root, "keep.txt", "hello\n")
	writeTestFile(t, root, "ignored.txt", "secret\n")
	writeTestFile(t, root, "build/out.bin", "artifact\n")
	writeTestFile(t, root, "sub/nested.go", "package sub\n")

	uncached, cache := snapshot(t, root, nil, time.Now().Add(time.Hour))
	require.Len(t, cache, len(uncached), "every file is cached")

	cached, _ := snapshot(t, root, cache, time.Now().Add(time.Hour))
	assert.Equal(t, uncached, cached)
}
