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
	"crypto/sha256"
	"encoding/hex"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-billy/v6"
	"github.com/go-git/go-billy/v6/osfs"
	"github.com/go-git/go-git/v6/plumbing/format/gitignore"
)

// racyWindow is how old the stat of a file must be before its hash is cached.
// A file can change again within the resolution of its timestamps (one second
// or more on some file systems) and keep the same stat. Its hash is read
// again until its stat is older than this, as git does with racily clean
// index entries.
const racyWindow = 2 * time.Second

// CachedHash is the content hash of a file together with the stat of the file
// when it was hashed. While the stat stays the same, the content is taken to
// be the same.
type CachedHash struct {
	Size    int64 `json:"size"`
	ModTime int64 `json:"mtime"`
	// ChangeTime and Inode are zero on systems that do not report them.
	// ChangeTime catches a change that keeps the size and resets the
	// modification time, such as `touch -r`.
	ChangeTime int64  `json:"ctime,omitempty"`
	Inode      uint64 `json:"ino,omitempty"`
	Hash       string `json:"hash"`
}

// HashCache maps a repo-relative path (forward slashes) to the cached hash of
// the file.
type HashCache map[string]CachedHash

// SnapshotWorktreeCached returns a signature of the working tree
// (repo-relative path → SHA-256 content hash), honoring .gitignore and
// skipping the .git directory. A file whose stat matches its entry in cache is
// not read: its hash comes from the cache. It also returns the cache for the
// next snapshot, with the files that this snapshot saw. A nil cache hashes
// every file.
func SnapshotWorktreeCached(repoRoot string, cache HashCache) (map[string]string, HashCache, error) {
	return snapshotWorktree(osfs.New(repoRoot), repoRoot, cache, time.Now().Add(-racyWindow))
}

// snapshotWorktree walks repoRoot and hashes every regular file that is not
// ignored. The ignore rules are read from wtfs, the file system of repoRoot. A
// file with a stat older than cutoff goes into the returned cache. Symlinks
// and files that cannot be read are skipped. The walk never fails the caller:
// attribution is best-effort and must not block the agent.
func snapshotWorktree(wtfs billy.Filesystem, repoRoot string, cache HashCache, cutoff time.Time) (map[string]string, HashCache, error) {
	// The ignore rules are read as the walk goes down, one folder at a time,
	// so a folder that a rule excludes is never read (best-effort: a rules
	// file that cannot be read gives no rules rather than an error).
	rootPatterns, _ := gitignore.RootPatterns(wtfs)
	scopes := map[string]*gitignore.Scope{".": gitignore.NewScope(rootPatterns)}
	tracked := trackedPaths(repoRoot)
	trackedDirs := parentDirs(tracked)
	cutoffNano := cutoff.UnixNano()

	hashes := make(map[string]string)
	next := make(HashCache)
	err := filepath.WalkDir(repoRoot, func(p string, d iofs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries, keep walking
		}

		rel, relErr := filepath.Rel(repoRoot, p)
		if relErr != nil || rel == "." {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		parts := strings.Split(slashRel, "/")
		// The walk visits a folder before its entries, so the scope of the
		// parent is always there.
		scope := scopes[path.Dir(slashRel)]

		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			// When the rules of this folder cannot be read, the inherited
			// ones still apply.
			child, _ := scope.Descend(parts, func() ([]gitignore.Pattern, error) {
				own, _ := gitignore.DirPatterns(wtfs, parts)
				return own, nil
			})
			// An excluded folder is walked only for the tracked files below
			// it. No ignore rules are read there: its scope stays excluded.
			if child.Excluded() && !trackedDirs[slashRel] {
				return filepath.SkipDir
			}
			scopes[slashRel] = child

			return nil
		}

		if !d.Type().IsRegular() {
			return nil
		}
		// Ignore rules apply only to untracked files, matching git: a tracked
		// file that also matches a .gitignore pattern (e.g. force-added
		// generated code) is still part of the working tree and must be
		// snapshotted so edits to it are attributed, also below an ignored
		// directory.
		if scope.Match(parts, false) && !tracked[slashRel] {
			return nil
		}

		// The stat is taken before the content is read. A change after it
		// gives a new stat, so a stale hash is never cached under a current
		// stat.
		info, err := d.Info()
		if err != nil {
			return nil
		}
		entry := statEntry(info)

		// A file with a recent stat can change again without a change of its
		// stat, so its cached hash is neither read nor written.
		settled := entry.ModTime < cutoffNano && entry.ChangeTime < cutoffNano
		if cached, ok := cache[slashRel]; ok && settled && cached.sameStat(entry) {
			entry.Hash = cached.Hash
		} else {
			h, err := hashFileContent(p)
			if err != nil {
				return nil
			}
			entry.Hash = h
		}

		hashes[slashRel] = entry.Hash
		if settled {
			next[slashRel] = entry
		}

		return nil
	})

	return hashes, next, err
}

// parentDirs returns every folder (forward slashes) that holds one of paths,
// directly or below.
func parentDirs(paths map[string]bool) map[string]bool {
	dirs := make(map[string]bool)
	for p := range paths {
		for dir := path.Dir(p); dir != "." && !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}

	return dirs
}

// statEntry returns the stat part of a cache entry for a file.
func statEntry(info iofs.FileInfo) CachedHash {
	entry := CachedHash{Size: info.Size(), ModTime: info.ModTime().UnixNano()}
	entry.ChangeTime, entry.Inode = changeTimeAndInode(info)

	return entry
}

// sameStat reports whether c and other have the same stat.
func (c CachedHash) sameStat(other CachedHash) bool {
	return c.Size == other.Size && c.ModTime == other.ModTime &&
		c.ChangeTime == other.ChangeTime && c.Inode == other.Inode
}

// trackedPaths returns the set of repo-relative paths (forward-slash separated)
// recorded in the git index. Best-effort: returns nil when the repository or
// its index cannot be read, in which case ignore rules apply to every file.
func trackedPaths(repoRoot string) map[string]bool {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil
	}

	idx, err := repo.Storer.Index()
	if err != nil {
		return nil
	}

	tracked := make(map[string]bool, len(idx.Entries))
	for _, e := range idx.Entries {
		tracked[e.Name] = true
	}

	return tracked
}

// hashFileContent returns the hex-encoded SHA-256 of the file's content.
func hashFileContent(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}
