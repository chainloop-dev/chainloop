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
	"io"
	"os/exec"
	"time"

	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials/aicodingsession"
)

// lookPath finds a binary on the PATH. Tests replace it to pick a client.
var lookPath = exec.LookPath

// NewGitClient returns the client that runs the git binary when one is on
// the PATH, and the go-git client otherwise. The git binary is many times
// faster on a long history, for example for blame.
func NewGitClient() Client {
	if _, err := lookPath("git"); err == nil {
		return NewExecClient()
	}

	return NewGoGitClient()
}

// File statuses reported in aicodingsession.FileChange.Status. The control
// plane buckets on these exact strings when it ingests the evidence, so they
// are a wire contract, not free-form labels.
const (
	StatusCreated  = "created"
	StatusModified = "modified"
	StatusDeleted  = "deleted"
	StatusRenamed  = "renamed"
)

// FileLines holds the lines that one commit added to and removed from a file,
// without their line ends.
type FileLines struct {
	Path string
	// OldPath is the path of the file in the parent, set when the commit
	// renamed the file.
	OldPath string
	Added   []string
	Removed []string
	// Hunks holds the same lines, split into the hunks of the diff.
	Hunks []Hunk
}

// Hunk is one run of removed and added lines of a diff.
type Hunk struct {
	// OldStart is the line of the parent's file where the hunk starts,
	// counting from one: the first removed line, or the line that the added
	// lines go before. Removed line i is line OldStart+i of the parent.
	OldStart int
	Removed  []string
	Added    []string
}

// BlameLine is one line of a file, with the commit that last wrote it.
type BlameLine struct {
	SHA  string
	Text string
}

// Client abstracts git operations so the implementation can be swapped
// (e.g. from exec-based to go-git).
// BranchCommit is a commit of the current branch.
type BranchCommit struct {
	SHA         string
	Message     string
	CommittedAt time.Time
	// Parents is the number of parents. A merge commit has more than one.
	Parents int
}

// CommitFileReader reads blob sizes and contents for a single resolved commit
// without repeating revision or tree lookups across batches. Close releases
// any underlying resources when done. It is not safe for concurrent use.
type CommitFileReader interface {
	io.Closer
	// Size returns the committed blob size in bytes for path, and whether path
	// exists as a blob at the commit.
	Size(path string) (int64, bool)
	// ReadBatch reads committed blob contents for paths in one operation,
	// keeping absent paths mapped to nil.
	ReadBatch(paths []string) (map[string][]byte, error)
	// ReadFile reads committed blob content for a single path, or returns nil
	// when absent.
	ReadFile(path string) ([]byte, error)
	// OpenFile opens a streaming reader for path, or returns (nil, nil) when
	// absent.
	OpenFile(path string) (io.ReadCloser, error)
}

type Client interface {
	// Context collects repository metadata: remote URL, branch, commits since base.
	Context(repoRoot string) (*aicodingsession.GitContext, error)
	// CodeChanges collects file-level diff stats between the merge base and HEAD.
	CodeChanges(repoRoot string) (*aicodingsession.CodeChanges, error)
	// CodeChangesForRange collects file-level diff stats for a specific commit range.
	// The range covers startSHA^..endSHA (i.e. changes introduced by the commits).
	CodeChangesForRange(repoRoot, startSHA, endSHA string) (*aicodingsession.CodeChanges, error)
	// CodeChangesForCommits collects file-level diff stats for the union of the
	// provided commit SHAs. Each commit's parent..commit diff is computed
	// individually and summed by file path, so a non-contiguous set (e.g. one
	// session's commits interleaved with another's on the same branch) is
	// handled correctly. The order in which commits are visited is unspecified;
	// per-file Status reflects the most recently visited commit's view.
	CodeChangesForCommits(repoRoot string, shas []string) (*aicodingsession.CodeChanges, error)
	// CommitLines returns, for each file that the commit changed against its
	// first parent, the content of the lines it added and removed. Binary
	// files are left out. A renamed file shows the lines that changed, under
	// its new path, with its old path.
	CommitLines(repoRoot, sha string) ([]FileLines, error)
	// Renames returns, for each file that was renamed between two revisions,
	// its new path by its old path.
	Renames(repoRoot, from, to string) (map[string]string, error)
	// FileAt returns the content of a repo-relative path at a commit, or nil
	// when the commit does not hold the path.
	FileAt(repoRoot, sha, path string) ([]byte, error)
	// FilesAt returns base content for each path, or nil for paths absent at sha.
	FilesAt(repoRoot, sha string, paths []string) (map[string][]byte, error)
	// PrepareCommitFiles resolves sha and its tree once, returning a reader
	// for querying blob sizes, reading batches, and streaming oversized blobs.
	PrepareCommitFiles(repoRoot, sha string, paths []string) (CommitFileReader, error)
	// Blame returns each line of a repo-relative path at a revision, with the
	// commit that last wrote it, or nil when the revision does not hold the
	// path.
	Blame(repoRoot, rev, path string) ([]BlameLine, error)
	// CommitHeadInfo returns the SHA and message of HEAD.
	CommitHeadInfo(repoRoot string) (sha, message string, err error)
	// HeadAuthorTime returns the author date of HEAD.
	HeadAuthorTime(repoRoot string) (time.Time, error)
	// GeneratedMatcher returns a predicate that reports whether a repo-relative
	// path is marked linguist-generated=true in the repository's .gitattributes.
	// Implementations must return a no-op matcher (always false) when attributes
	// can't be read — filtering is best-effort and must not block attribution.
	GeneratedMatcher(repoRoot string) func(path string) bool
	// StagedFiles returns repo-relative paths of files staged for the current commit.
	StagedFiles(repoRoot string) ([]string, error)
	// SnapshotIndex returns staged regular-file paths and their blob hashes.
	SnapshotIndex(repoRoot string) (map[string]string, error)
	// IndexFile returns the staged content for a repo-relative path.
	IndexFile(repoRoot, path string) ([]byte, error)
	// IndexBlobs returns the content of the supplied snapshot hashes by path.
	IndexBlobs(repoRoot string, hashes map[string]string) (map[string][]byte, error)
	// IsMergeCommit reports whether the commit identified by sha has more than
	// one parent. Returns an error when the commit cannot be resolved.
	IsMergeCommit(repoRoot, sha string) (bool, error)
	// BranchCommitSHAs returns the SHAs reachable from HEAD that are not
	// reachable from the default remote branch (HEAD ^merge-base). The merge
	// base itself is excluded. HEAD comes first, and on a linear branch each
	// commit comes before its parents.
	BranchCommitSHAs(repoRoot string) ([]string, error)
	// BranchCommits returns the commits of BranchCommitSHAs, in the same
	// order, whose message contains grep. An empty grep returns every commit.
	// It reads all of them in one pass.
	BranchCommits(repoRoot, grep string) ([]BranchCommit, error)
	// LocalReachableSHAs returns the union of SHAs reachable from every
	// local branch tip (refs/heads/*). Used by the post-push GC to identify
	// CommitRecords that are still alive on at least one branch — anything
	// missing is an orphan from a deleted branch or a pre-rebase rewrite and
	// is safe to drop.
	LocalReachableSHAs(repoRoot string) (map[string]bool, error)
}
