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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/cli/internal/trace"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/attribution"
	tracegit "github.com/chainloop-dev/chainloop/app/cli/internal/trace/git"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/state"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials/aicodingsession"
	jwtMiddleware "github.com/go-kratos/kratos/v2/middleware/auth/jwt"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrePushFailure(t *testing.T) {
	expired := jwtMiddleware.ErrTokenExpired.GRPCStatus().Err()

	testCases := []struct {
		name         string
		err          error
		requireTrace bool
		wantErr      bool
		wantLog      string
	}{
		{name: "requireTrace blocks the push", err: expired, requireTrace: true, wantErr: true},
		{name: "auth failure warns with the fix", err: expired, wantLog: `please run \"chainloop auth login\" again`},
		{name: "other failure warns with the cause", err: errors.New("boom"), wantLog: "boom"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := PrePushFailure(tc.err, tc.requireTrace, zerolog.New(&buf))

			if tc.wantErr {
				require.ErrorIs(t, err, tc.err)
				assert.Empty(t, buf.String(), "the error is logged once, by main")
				return
			}

			require.NoError(t, err)
			assert.Contains(t, buf.String(), `"level":"warn"`)
			assert.Contains(t, buf.String(), tc.wantLog)
		})
	}
}

// Fixture names reused across the session-matching tests.
const (
	sessionA           = "session-a"
	sessionB           = "session-b"
	srcFoo             = "src/foo.go"
	srcBar             = "src/bar.go"
	srcBaz             = "src/baz.go"
	providerClaudeCode = "claude-code"
)

func TestEvidenceName(t *testing.T) {
	t.Run("truncates long session ID", func(t *testing.T) {
		name := evidenceName("abcdefghijklmnop")
		assert.Equal(t, "ai-coding-session-abcdef", name)
	})

	t.Run("handles short session ID", func(t *testing.T) {
		name := evidenceName("abc")
		assert.Equal(t, "ai-coding-session-abc", name)
	})
}

func TestMatchSessionsToFiles(t *testing.T) {
	edited := time.Date(2026, 4, 28, 10, 0, 0, 0, time.UTC)
	attrs := []*state.AILineAttribution{
		{
			SessionID: sessionA,
			Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
			Pending:   map[string]state.PendingEdit{srcFoo: {At: edited}},
		},
		{
			SessionID: sessionB,
			Files:     map[string][]aicodingsession.LineRange{srcBar: {{Start: 1, End: 5}}},
			Pending:   map[string]state.PendingEdit{srcBar: {At: edited}},
		},
		{
			SessionID: "session-c",
			Files:     map[string][]aicodingsession.LineRange{srcBaz: {{Start: 1, End: 3}}},
			Pending:   map[string]state.PendingEdit{srcBaz: {At: edited}},
		},
	}

	t.Run("matches sessions that touched staged files", func(t *testing.T) {
		ids := matchSessionsToFiles(attrs, []string{srcFoo, srcBar})
		assert.Equal(t, []string{sessionA, sessionB}, ids)
	})

	t.Run("no match returns nil", func(t *testing.T) {
		ids := matchSessionsToFiles(attrs, []string{"src/other.go"})
		assert.Nil(t, ids)
	})

	t.Run("empty staged files returns nil", func(t *testing.T) {
		ids := matchSessionsToFiles(attrs, nil)
		assert.Nil(t, ids)
	})

	t.Run("empty attrs returns nil", func(t *testing.T) {
		ids := matchSessionsToFiles(nil, []string{srcFoo})
		assert.Nil(t, ids)
	})

	t.Run("result is sorted", func(t *testing.T) {
		ids := matchSessionsToFiles(attrs, []string{srcBaz, srcFoo})
		assert.Equal(t, []string{sessionA, "session-c"}, ids)
	})

	t.Run("ignores a session whose ranges were already committed", func(t *testing.T) {
		// The regression this guards: a finished session keeps its full range
		// history in Files, so matching on that would credit it on every later
		// commit touching src/foo.go — days or weeks after it ended.
		committed := []*state.AILineAttribution{{
			SessionID: sessionA,
			Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
			Pending:   map[string]state.PendingEdit{},
		}}

		assert.Nil(t, matchSessionsToFiles(committed, []string{srcFoo}))
	})

	t.Run("ignores a legacy attribution with no pending set", func(t *testing.T) {
		legacy := []*state.AILineAttribution{{
			SessionID: sessionA,
			Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
		}}

		assert.Nil(t, matchSessionsToFiles(legacy, []string{srcFoo}))
	})

	t.Run("the session that edited a file last owns it", func(t *testing.T) {
		contested := []*state.AILineAttribution{
			{
				SessionID: sessionA,
				Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
				Pending:   map[string]state.PendingEdit{srcFoo: {At: edited}},
			},
			{
				SessionID: sessionB,
				Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
				Pending:   map[string]state.PendingEdit{srcFoo: {At: edited.Add(time.Minute)}},
			},
		}

		assert.Equal(t, []string{sessionB}, matchSessionsToFiles(contested, []string{srcFoo}))
	})

	t.Run("ownership is per file, not per session", func(t *testing.T) {
		// session-b won src/foo.go, but session-a still owns the bar.go edit
		// it has pending, so both belong on a commit staging the two files.
		split := []*state.AILineAttribution{
			{
				SessionID: sessionA,
				Files: map[string][]aicodingsession.LineRange{
					srcFoo: {{Start: 1, End: 10}},
					srcBar: {{Start: 1, End: 5}},
				},
				Pending: map[string]state.PendingEdit{srcFoo: {At: edited}, srcBar: {At: edited}},
			},
			{
				SessionID: sessionB,
				Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
				Pending:   map[string]state.PendingEdit{srcFoo: {At: edited.Add(time.Minute)}},
			},
		}

		assert.Equal(t, []string{sessionA, sessionB}, matchSessionsToFiles(split, []string{srcFoo, srcBar}))
	})

	t.Run("a tie breaks deterministically", func(t *testing.T) {
		tied := []*state.AILineAttribution{
			{
				SessionID: "session-z",
				Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
				Pending:   map[string]state.PendingEdit{srcFoo: {At: edited}},
			},
			{
				SessionID: sessionA,
				Files:     map[string][]aicodingsession.LineRange{srcFoo: {{Start: 1, End: 10}}},
				Pending:   map[string]state.PendingEdit{srcFoo: {At: edited}},
			},
		}

		// Repeated because map iteration order varies between runs.
		for range 20 {
			assert.Equal(t, []string{sessionA}, matchSessionsToFiles(tied, []string{srcFoo}))
		}
	})
}

func TestAppendTrailer(t *testing.T) {
	writeMsg := func(t *testing.T, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
		require.NoError(t, os.WriteFile(path, []byte(content), 0600))

		return path
	}

	t.Run("appends trailer after blank line", func(t *testing.T) {
		path := writeMsg(t, "fix: resolve login bug\n")
		require.NoError(t, appendTrailer(path, []string{"id-1", "id-2"}))

		got, _ := os.ReadFile(path)
		assert.Equal(t, "fix: resolve login bug\n\nChainloop-Trace-Sessions: id-1, id-2\n", string(got))
	})

	t.Run("handles multi-line messages", func(t *testing.T) {
		path := writeMsg(t, "feat: add auth\n\nThis adds OAuth2 support.\n")
		require.NoError(t, appendTrailer(path, []string{"s1"}))

		got, _ := os.ReadFile(path)
		assert.Contains(t, string(got), "This adds OAuth2 support.\n\nChainloop-Trace-Sessions: s1\n")
	})

	t.Run("skips if trailer already present", func(t *testing.T) {
		original := "fix: bug\n\nChainloop-Trace-Sessions: existing-id\n"
		path := writeMsg(t, original)
		require.NoError(t, appendTrailer(path, []string{"new-id"}))

		got, _ := os.ReadFile(path)
		assert.Equal(t, original, string(got))
	})

	t.Run("single session ID", func(t *testing.T) {
		path := writeMsg(t, "chore: cleanup\n")
		require.NoError(t, appendTrailer(path, []string{"only-one"}))

		got, _ := os.ReadFile(path)
		assert.Contains(t, string(got), "Chainloop-Trace-Sessions: only-one\n")
	})

	t.Run("strips trailing newlines before adding blank line", func(t *testing.T) {
		path := writeMsg(t, "fix: something\n\n\n\n")
		require.NoError(t, appendTrailer(path, []string{"s1"}))

		got, _ := os.ReadFile(path)
		assert.Equal(t, "fix: something\n\nChainloop-Trace-Sessions: s1\n", string(got))
	})
}

// fakeBranchClient is a stub implementation of tracegit.Client for testing
// filterCurrentBranchCommits in isolation.
type fakeBranchClient struct {
	branchSHAs []string
	branchErr  error
	mergeSHAs  map[string]bool
	mergeErr   error
}

func (f *fakeBranchClient) Context(string) (*aicodingsession.GitContext, error) {
	return &aicodingsession.GitContext{}, nil
}

func (f *fakeBranchClient) CodeChanges(string) (*aicodingsession.CodeChanges, error) {
	return &aicodingsession.CodeChanges{}, nil
}

func (f *fakeBranchClient) CodeChangesForRange(string, string, string) (*aicodingsession.CodeChanges, error) {
	return &aicodingsession.CodeChanges{}, nil
}

func (f *fakeBranchClient) CodeChangesForCommits(string, []string) (*aicodingsession.CodeChanges, error) {
	return &aicodingsession.CodeChanges{}, nil
}

func (f *fakeBranchClient) CommitLines(string, string) ([]tracegit.FileLines, error) {
	return nil, nil
}

func (f *fakeBranchClient) FileAt(string, string, string) ([]byte, error) { return nil, nil }
func (f *fakeBranchClient) FilesAt(string, string, []string) (map[string][]byte, error) {
	return nil, nil
}
func (f *fakeBranchClient) PrepareCommitFiles(string, string, []string) (tracegit.CommitFileReader, error) {
	return nil, nil
}
func (f *fakeBranchClient) Renames(string, string, string) (map[string]string, error) {
	return nil, nil
}

func (f *fakeBranchClient) Blame(string, string, string) ([]tracegit.BlameLine, error) {
	return nil, nil
}

func (f *fakeBranchClient) CommitHeadInfo(string) (string, string, error) { return "", "", nil }
func (f *fakeBranchClient) HeadAuthorTime(string) (time.Time, error)      { return time.Time{}, nil }
func (f *fakeBranchClient) BranchCommits(string, string) ([]tracegit.BranchCommit, error) {
	return nil, nil
}
func (f *fakeBranchClient) GeneratedMatcher(string) func(string) bool {
	return func(string) bool { return false }
}
func (f *fakeBranchClient) StagedFiles(string) ([]string, error) { return nil, nil }
func (f *fakeBranchClient) SnapshotIndex(string) (map[string]string, error) {
	return nil, nil
}
func (f *fakeBranchClient) IndexFile(string, string) ([]byte, error) {
	return nil, nil
}

func (f *fakeBranchClient) IndexBlobs(string, map[string]string) (map[string][]byte, error) {
	return nil, nil
}

func (f *fakeBranchClient) IsMergeCommit(_, sha string) (bool, error) {
	return f.mergeSHAs[sha], f.mergeErr
}

func (f *fakeBranchClient) BranchCommitSHAs(string) ([]string, error) {
	return f.branchSHAs, f.branchErr
}

func (f *fakeBranchClient) LocalReachableSHAs(string) (map[string]bool, error) {
	return nil, nil
}

func TestFilterCurrentBranchCommits(t *testing.T) {
	rec := func(sha string) *state.CommitRecord { return &state.CommitRecord{SHA: sha} }

	t.Run("drops orphans not in branch", func(t *testing.T) {
		client := &fakeBranchClient{branchSHAs: []string{"new1", "new2"}}
		got := filterCurrentBranchCommits(client, "/repo",
			[]*state.CommitRecord{rec("old1"), rec("new1"), rec("new2"), rec("old2")},
			zerolog.Nop(),
		)

		require.Len(t, got, 2)
		assert.Equal(t, "new1", got[0].SHA)
		assert.Equal(t, "new2", got[1].SHA)
	})

	t.Run("drops merge commits even when in branch", func(t *testing.T) {
		client := &fakeBranchClient{
			branchSHAs: []string{"a", "merge", "b"},
			mergeSHAs:  map[string]bool{"merge": true},
		}
		got := filterCurrentBranchCommits(client, "/repo",
			[]*state.CommitRecord{rec("a"), rec("merge"), rec("b")},
			zerolog.Nop(),
		)

		require.Len(t, got, 2)
		assert.Equal(t, "a", got[0].SHA)
		assert.Equal(t, "b", got[1].SHA)
	})

	t.Run("returns input unchanged on branch enumeration error", func(t *testing.T) {
		client := &fakeBranchClient{branchErr: assert.AnError}
		input := []*state.CommitRecord{rec("a"), rec("b")}
		got := filterCurrentBranchCommits(client, "/repo", input, zerolog.Nop())
		assert.Equal(t, input, got)
	})
}

func TestRunTracePushEmpty(t *testing.T) {
	t.Run("AllowEmpty=false returns nil when there are no AI commits", func(t *testing.T) {
		_, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		err := RunTracePush(t.Context(), zerolog.Nop(), RunTracePushOpts{})
		require.NoError(t, err, "no commits + AllowEmpty=false must short-circuit cleanly")
	})

	t.Run("AllowEmpty=true returns nil when there are no sessions either", func(t *testing.T) {
		_, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		err := RunTracePush(t.Context(), zerolog.Nop(), RunTracePushOpts{AllowEmpty: true})
		require.NoError(t, err, "no commits + no sessions must short-circuit cleanly even under AllowEmpty")
	})
}

// TestRunTracePush_SkipsWhenAllTracked verifies that the pre-push hook
// short-circuits when every AI-assisted commit on the branch has already
// been marked tracked by a previous successful push. This is the core
// dedup behaviour for back-to-back `git push` (and `git push --tags`)
// invocations that introduce no new commits.
func TestRunTracePush_SkipsWhenAllTracked(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Use the SHA of the initial commit so filterCurrentBranchCommits keeps
	// the record (it drops SHAs not reachable from HEAD).
	sha := headSHA(t, dir)
	rec := &state.CommitRecord{
		SHA:        sha,
		Message:    "initial",
		SessionIDs: []string{"sess-1"},
		Timestamp:  state.NowTimestamp(),
		Tracked:    true,
	}
	require.NoError(t, store.SaveCommitRecord(rec))

	// AllowEmpty=false matches the pre-push hook caller. With every AI
	// commit already tracked, RunTracePush must return nil without
	// attempting to contact the executor.
	err := RunTracePush(t.Context(), zerolog.Nop(), RunTracePushOpts{})
	require.NoError(t, err, "all tracked AI commits must short-circuit cleanly")

	// Record should still be on disk and still marked tracked (we skipped
	// before any wipe could run).
	got := mustLoadRecord(t, store, sha)
	assert.True(t, got.Tracked, "tracked flag must survive the short-circuit")
}

// TestCommitRecord_TrackedRoundTrip verifies that the new Tracked field
// round-trips through JSON and that legacy records written before this
// change (no `tracked` key on disk) decode as Tracked=false.
func TestCommitRecord_TrackedRoundTrip(t *testing.T) {
	gitDir := t.TempDir()
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	t.Run("tracked=true round-trips", func(t *testing.T) {
		rec := &state.CommitRecord{
			SHA:        "abc",
			Message:    "m",
			SessionIDs: []string{"sess-1"},
			Timestamp:  state.NowTimestamp(),
			Tracked:    true,
		}
		require.NoError(t, store.SaveCommitRecord(rec))

		all, err := store.LoadAllCommitRecords()
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.True(t, all[0].Tracked)
	})

	t.Run("legacy record without tracked key decodes as false", func(t *testing.T) {
		legacyDir := t.TempDir()
		require.NoError(t, state.NewGitStore(legacyDir).InitTraceDir())

		raw := `{"sha":"def","message":"legacy","session_ids":["sess-1"],"timestamp":"2026-01-01T00:00:00Z"}`
		path := filepath.Join(legacyDir, "chainloop-trace", "commits", "def.json")
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))

		all, err := state.NewGitStore(legacyDir).LoadAllCommitRecords()
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.False(t, all[0].Tracked, "legacy records must default to untracked")
	})
}

// initGitRepo creates a real git repo in dir and chdirs into it for the test.
// Restores cwd at teardown.
func initGitRepo(t *testing.T) (dir, gitDir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not found")
	}

	// Resolve symlinks: on macOS t.TempDir() hands back /var/folders/... while
	// the repo root resolves to /private/var/folders/..., and the mismatch makes
	// the repo-relative paths under test come out as "../.." escapes.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, string(out))
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@test.com")
	run("config", "user.name", "Test")
	run("config", "commit.gpgsign", "false")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "init.txt"), []byte("init"), 0600))
	run("add", "init.txt")
	run("commit", "-m", "initial")

	cwd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	return dir, filepath.Join(dir, ".git")
}

// runGit runs git in dir, failing the test on error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, string(out))
}

// filesAtCountingClient records whether callers prepare a single commit reader
// and use batched reads rather than issuing repeated revision/tree lookups or
// per-file reads.
type filesAtCountingClient struct {
	tracegit.Client
	prepareCalls    int
	readBatchCalls  int
	readFileCalls   int
	openFileCalls   int
	requestedPaths  []string
	batches         [][]string
	openFileAtPaths []string
	forcePrepareErr error
	forceBatchErr   error
}

type countingCommitFileReader struct {
	tracegit.CommitFileReader
	parent *filesAtCountingClient
}

func (c *filesAtCountingClient) PrepareCommitFiles(repoRoot, sha string, paths []string) (tracegit.CommitFileReader, error) {
	c.prepareCalls++
	if c.forcePrepareErr != nil {
		return nil, c.forcePrepareErr
	}

	reader, err := c.Client.PrepareCommitFiles(repoRoot, sha, paths)
	if err != nil {
		return nil, err
	}

	return &countingCommitFileReader{
		CommitFileReader: reader,
		parent:           c,
	}, nil
}

func (r *countingCommitFileReader) ReadBatch(paths []string) (map[string][]byte, error) {
	r.parent.readBatchCalls++
	r.parent.requestedPaths = append(r.parent.requestedPaths, paths...)
	r.parent.batches = append(r.parent.batches, append([]string(nil), paths...))
	if r.parent.forceBatchErr != nil {
		return nil, r.parent.forceBatchErr
	}

	return r.CommitFileReader.ReadBatch(paths)
}

func (r *countingCommitFileReader) ReadFile(path string) ([]byte, error) {
	r.parent.readFileCalls++

	return r.CommitFileReader.ReadFile(path)
}

func (r *countingCommitFileReader) OpenFile(path string) (io.ReadCloser, error) {
	r.parent.openFileCalls++
	r.parent.openFileAtPaths = append(r.parent.openFileAtPaths, path)

	return r.CommitFileReader.OpenFile(path)
}

func TestSettleCommittedLines_BatchesUniquePendingPathsAcrossSessions(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	files := map[string]string{
		"first.go":  "package first\n",
		"shared.go": "package shared\n",
	}
	for path, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte(content), 0600))
	}

	require.NoError(t, store.RecordLineRanges("sess-a", "first.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))
	require.NoError(t, store.RecordLineRanges("sess-a", "shared.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))
	require.NoError(t, store.RecordLineRanges("sess-b", "shared.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))

	runGit(t, dir, "add", "first.go", "shared.go")
	runGit(t, dir, "commit", "-m", "feat: add shared files")
	sha := headSHA(t, dir)

	client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
	require.NoError(t, settleCommittedLines(client, store, dir, sha, []string{"sess-a", "sess-b"}))

	assert.Equal(t, 1, client.prepareCalls, "commit revision/tree should be resolved once")
	assert.Equal(t, 1, client.readBatchCalls, "all pending files should be fetched in one batch")
	assert.Zero(t, client.readFileCalls, "the successful batch should not fall back to per-file reads")
	assert.Zero(t, client.openFileCalls, "normal-sized files should not use streaming fallback")
	assert.ElementsMatch(t, []string{"first.go", "shared.go"}, client.requestedPaths,
		"each unique pending path should be requested exactly once")
}

func TestSettleCommittedLines_SplitsIntoByteBoundedBatchesAndDeduplicatesAcrossSessions(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Each file is 20 bytes in commit and 20 bytes in worktree (40 bytes total per path).
	// With a 90-byte budget, at most 2 paths (80 bytes) fit in a single batch.
	files := map[string]string{
		"a.txt": strings.Repeat("a", 19) + "\n",
		"b.txt": strings.Repeat("b", 19) + "\n",
		"c.txt": strings.Repeat("c", 19) + "\n",
		"d.txt": strings.Repeat("d", 19) + "\n",
		"e.txt": strings.Repeat("e", 19) + "\n",
	}
	for path, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte(content), 0600))
		require.NoError(t, store.RecordEdit("sess-a", path, state.EditRecord{
			Lines:      state.LineSet{Added: []string{attribution.Fingerprint("line-" + path)}},
			AddedCount: 1,
		}))
		require.NoError(t, store.RecordEdit("sess-b", path, state.EditRecord{
			Lines:      state.LineSet{Added: []string{attribution.Fingerprint("line-" + path)}},
			AddedCount: 1,
		}))
	}

	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "feat: add five files")
	sha := headSHA(t, dir)

	// Modify e.txt in worktree after commit so it is dirty, while a-d stay clean.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "e.txt"), []byte("modified\n"), 0600))

	const budget int64 = 90
	client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
	require.NoError(t, settleCommittedLinesWithBudget(client, store, dir, sha, []string{"sess-a", "sess-b"}, budget))

	assert.Equal(t, 1, client.prepareCalls, "multiple batches must reuse one prepared commit reader")
	assert.Equal(t, 3, client.readBatchCalls, "five 40-byte paths with 90-byte budget should split into 3 batches")
	assert.Zero(t, client.readFileCalls)
	assert.Zero(t, client.openFileCalls)
	assert.Len(t, client.requestedPaths, 5, "shared paths across sessions must be read only once")
	for _, batch := range client.batches {
		var batchBytes int64
		for _, p := range batch {
			info, err := os.Stat(filepath.Join(dir, p))
			require.NoError(t, err)
			batchBytes += info.Size() + int64(len(files[p]))
		}
		assert.LessOrEqual(t, batchBytes, budget, "aggregate batch content must stay within budget")
	}

	// Both sessions should have identical settlement: a-d clean (settled), e dirty (still open).
	for _, sid := range []string{"sess-a", "sess-b"} {
		attr := store.LoadAILineAttribution(sid)
		assert.Empty(t, attr.Pending, "all paths were part of the commit")
		assert.Empty(t, attr.Open["a.txt"].Added)
		assert.Empty(t, attr.Open["e.txt"].Added, "modified line was replaced in worktree, so it closes too")
	}
}

func TestSettleCommittedLines_StreamsOversizedFilesWithoutUnboundedBatching(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Normal file (20 bytes) + two oversized files (exceeding 100-byte budget).
	small := "small line\n"
	bigClean := strings.Repeat("clean line\n", 20) // 220 bytes
	bigDirty := strings.Repeat("dirty line\n", 20) // 220 bytes

	require.NoError(t, os.WriteFile(filepath.Join(dir, "small.txt"), []byte(small), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big_clean.txt"), []byte(bigClean), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big_dirty.txt"), []byte(bigDirty), 0600))

	require.NoError(t, store.RecordEdit("sess-a", "small.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint("small line")}}, AddedCount: 1}))
	require.NoError(t, store.RecordEdit("sess-a", "big_clean.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint("clean line")}}, AddedCount: 1}))
	require.NoError(t, store.RecordEdit("sess-a", "big_dirty.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint("dirty line"), attribution.Fingerprint("kept line")}}, AddedCount: 2}))

	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "feat: add small and oversized files")
	sha := headSHA(t, dir)

	// In worktree, big_dirty.txt still has "kept line" plus an extra human edit, so it's dirty.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big_dirty.txt"), []byte("kept line\nextra\n"), 0600))

	client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
	require.NoError(t, settleCommittedLinesWithBudget(client, store, dir, sha, []string{"sess-a"}, 100))

	assert.Equal(t, 1, client.prepareCalls)
	assert.Equal(t, 1, client.readBatchCalls)
	assert.Equal(t, []string{"small.txt"}, client.requestedPaths, "oversized files must not be passed to ReadBatch")
	assert.Zero(t, client.readFileCalls)
	assert.ElementsMatch(t, []string{"big_clean.txt", "big_dirty.txt"}, client.openFileAtPaths)

	attr := store.LoadAILineAttribution("sess-a")
	assert.Empty(t, attr.Open["small.txt"].Added)
	assert.Empty(t, attr.Open["big_clean.txt"].Added)
	// "dirty line" was replaced (settled), while "kept line" remains in worktree and stays open.
	assert.Equal(t, 1, len(attr.Open["big_dirty.txt"].Added))
}

func TestSettleCommittedLines_OversizedMultipleSessionsCandidateCounts(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Oversized file (> 100-byte budget) with many unique lines plus duplicate lines.
	var commitBuf strings.Builder
	for i := range 50 {
		fmt.Fprintf(&commitBuf, "unique-committed-%d\n", i)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.txt"), []byte(commitBuf.String()), 0600))

	fpDup := attribution.Fingerprint("shared-dup")
	fpAOnly := attribution.Fingerprint("a-only-missing")
	fpBOnly := attribution.Fingerprint("b-only-present")

	// Session A has 2 copies of shared-dup and 1 copy of a-only-missing.
	require.NoError(t, store.RecordEdit("sess-a", "big.txt", state.EditRecord{
		Lines:      state.LineSet{Added: []string{fpDup, fpDup, fpAOnly}},
		AddedCount: 3,
	}))
	// Session B has 3 copies of shared-dup and 1 copy of b-only-present.
	require.NoError(t, store.RecordEdit("sess-b", "big.txt", state.EditRecord{
		Lines:      state.LineSet{Added: []string{fpDup, fpDup, fpDup, fpBOnly}},
		AddedCount: 4,
	}))

	runGit(t, dir, "add", "big.txt")
	runGit(t, dir, "commit", "-m", "feat: add oversized file")
	sha := headSHA(t, dir)

	// In worktree, keep 2 copies of shared-dup (so sess-a keeps both, sess-b loses 1)
	// and 1 copy of b-only-present, plus many unrelated unique lines.
	var wtBuf strings.Builder
	for i := range 50 {
		fmt.Fprintf(&wtBuf, "unrelated-wt-%d\n", i)
	}
	wtBuf.WriteString("shared-dup\n  shared-dup  \nb-only-present\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "big.txt"), []byte(wtBuf.String()), 0600))

	client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
	require.NoError(t, settleCommittedLinesWithBudget(client, store, dir, sha, []string{"sess-a", "sess-b"}, 100))
	assert.Equal(t, []string{"big.txt"}, client.openFileAtPaths)

	attrA := store.LoadAILineAttribution("sess-a")
	assert.Equal(t, 2, attrA.Open["big.txt"].Added[fpDup], "sess-a keeps both copies present in worktree")
	assert.Zero(t, attrA.Open["big.txt"].Added[fpAOnly], "missing line in worktree is settled")

	attrB := store.LoadAILineAttribution("sess-b")
	assert.Equal(t, 2, attrB.Open["big.txt"].Added[fpDup], "sess-b retains 2 of 3 copies (1 missing copy settled)")
	assert.Equal(t, 1, attrB.Open["big.txt"].Added[fpBOnly], "b-only-present remains open")
}

func TestSettleCommittedLines_MissingUnreadableAndFallbackErrors(t *testing.T) {
	t.Run("missing worktree and unreadable worktree are not marked clean", func(t *testing.T) {
		dir, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		require.NoError(t, os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gone.txt"), []byte("hello\n"), 0600))
		require.NoError(t, store.RecordEdit("sess-a", "empty.txt", state.EditRecord{
			Lines:        state.LineSet{Removed: []string{attribution.Fingerprint("still-open-if-dirty")}},
			RemovedCount: 1,
		}))
		require.NoError(t, store.RecordEdit("sess-a", "gone.txt", state.EditRecord{
			Lines:        state.LineSet{Removed: []string{attribution.Fingerprint("still-open-if-dirty")}},
			RemovedCount: 1,
		}))

		runGit(t, dir, "add", "-A")
		runGit(t, dir, "commit", "-m", "feat: add empty and gone")
		sha := headSHA(t, dir)

		// Remove gone.txt from worktree; make empty.txt unreadable.
		require.NoError(t, os.Remove(filepath.Join(dir, "gone.txt")))
		require.NoError(t, os.Chmod(filepath.Join(dir, "empty.txt"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "empty.txt"), 0o600) })

		client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
		require.NoError(t, settleCommittedLines(client, store, dir, sha, []string{"sess-a"}))

		attr := store.LoadAILineAttribution("sess-a")
		assert.Equal(t, 1, len(attr.Open["empty.txt"].Removed), "unreadable worktree file must not be marked clean")
		assert.Equal(t, 1, len(attr.Open["gone.txt"].Removed), "missing worktree file must not be marked clean")
	})

	t.Run("ReadBatch error falls back to ReadFile", func(t *testing.T) {
		dir, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0600))
		require.NoError(t, store.RecordEdit("sess-a", "a.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint("hello")}}, AddedCount: 1}))
		runGit(t, dir, "add", "a.txt")
		runGit(t, dir, "commit", "-m", "feat: add a")
		sha := headSHA(t, dir)

		client := &filesAtCountingClient{
			Client:        tracegit.NewGitClient(),
			forceBatchErr: errors.New("batch read failed"),
		}
		require.NoError(t, settleCommittedLines(client, store, dir, sha, []string{"sess-a"}))
		assert.Equal(t, 1, client.prepareCalls)
		assert.Equal(t, 1, client.readBatchCalls)
		assert.Equal(t, 1, client.readFileCalls)
	})

	t.Run("PrepareCommitFiles error does not treat files as absent or clean", func(t *testing.T) {
		dir, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0600))
		require.NoError(t, store.RecordEdit("sess-a", "a.txt", state.EditRecord{
			Lines: state.LineSet{
				Added:   []string{attribution.Fingerprint("hello")},
				Removed: []string{attribution.Fingerprint("still-open-if-unreadable")},
			},
			AddedCount:   1,
			RemovedCount: 1,
		}))
		runGit(t, dir, "add", "a.txt")
		runGit(t, dir, "commit", "-m", "feat: add a")
		sha := headSHA(t, dir)

		client := &filesAtCountingClient{
			Client:          tracegit.NewGitClient(),
			forcePrepareErr: errors.New("prepare failed"),
		}
		require.NoError(t, settleCommittedLines(client, store, dir, sha, []string{"sess-a"}))
		assert.Equal(t, 1, client.prepareCalls)
		assert.Zero(t, client.readBatchCalls)
		attr := store.LoadAILineAttribution("sess-a")
		assert.Equal(t, 1, len(attr.Open["a.txt"].Removed), "commit read failure must not mark file clean")
	})

	t.Run("settleBatch defers paths whose worktree and commit bytes exceed remaining budget", func(t *testing.T) {
		dir, gitDir := initGitRepo(t)
		store := state.NewGitStore(gitDir)
		require.NoError(t, store.InitTraceDir())

		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("a", 19)+"\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte(strings.Repeat("b", 19)+"\n"), 0600))
		require.NoError(t, store.RecordEdit("sess-a", "a.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint(strings.Repeat("a", 19))}}, AddedCount: 1}))
		require.NoError(t, store.RecordEdit("sess-a", "b.txt", state.EditRecord{Lines: state.LineSet{Added: []string{attribution.Fingerprint(strings.Repeat("b", 19))}}, AddedCount: 1}))

		runGit(t, dir, "add", "a.txt", "b.txt")
		runGit(t, dir, "commit", "-m", "feat: add a and b")
		sha := headSHA(t, dir)

		// Grow b.txt in worktree so a.txt (20+20=40) + b.txt (35+20=55) > 70,
		// simulating a file growing after os.Stat in partitionPendingPaths.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte(strings.Repeat("b", 34)+"\n"), 0600))

		client := &filesAtCountingClient{Client: tracegit.NewGitClient()}
		reader, err := client.PrepareCommitFiles(dir, sha, []string{"a.txt", "b.txt"})
		require.NoError(t, err)
		defer func() { _ = reader.Close() }()

		attrs := map[string]*state.AILineAttribution{"sess-a": store.LoadAILineAttribution("sess-a")}
		settledBySession := map[string]map[string]state.LineSet{"sess-a": {}}

		require.NoError(t, settleBatch(reader, dir, []string{"sess-a"}, attrs, map[string]tracegit.FileLines{}, []string{"a.txt", "b.txt"}, 70, settledBySession))
		assert.Equal(t, []string{"a.txt"}, client.requestedPaths)
		assert.Equal(t, []string{"b.txt"}, client.openFileAtPaths)
	})
}

func TestHandlePostCommit_UsesTrailerWhenPresent(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Make a commit whose message contains a Chainloop-Trace-Sessions trailer
	// but with NO matching ai-lines data (so file-based derivation would
	// return nothing). The trailer is what carries attribution forward across
	// rebase/cherry-pick.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rebased.txt"), []byte("hello"), 0600))
	runGit(t, dir, "add", "rebased.txt")
	runGit(t, dir, "commit", "-m", "feat: rebased work\n\nChainloop-Trace-Sessions: orig-1, orig-2\n")

	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	commits, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	require.Len(t, commits, 1)
	assert.Equal(t, []string{"orig-1", "orig-2"}, commits[0].SessionIDs)
}

// A session's attribution must only credit the commit that actually lands it.
// Before consumption tracking, the ai-lines ledger was matched in full on every
// commit, so a session that once edited a file kept being stamped onto later
// commits touching it — the whole foreign diff was then attributed to that
// session, with every file it had no ranges for reported as human-written.
func TestCommitLifecycle_SessionIsNotCreditedTwice(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	shared := filepath.Join(dir, "shared.go")
	require.NoError(t, os.WriteFile(shared, []byte("package main\n"), 0600))
	require.NoError(t, store.RecordLineRanges("sess-first", "shared.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))

	// Commit 1: the session edited shared.go, so it earns the trailer.
	msg := filepath.Join(dir, "msg1")
	require.NoError(t, os.WriteFile(msg, []byte("feat: first\n"), 0600))
	runGit(t, dir, "add", "shared.go")
	require.NoError(t, handleCommitMsg(msg, zerolog.Nop()))

	first, err := os.ReadFile(msg)
	require.NoError(t, err)
	require.Contains(t, string(first), "Chainloop-Trace-Sessions: sess-first")

	runGit(t, dir, "commit", "-F", msg)
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	// Commit 2: somebody else touches the same file. The finished session must
	// not be credited, even though its ledger still lists shared.go.
	require.NoError(t, os.WriteFile(shared, []byte("package main\n\nfunc main() {}\n"), 0600))
	msg2 := filepath.Join(dir, "msg2")
	require.NoError(t, os.WriteFile(msg2, []byte("chore: unrelated\n"), 0600))
	runGit(t, dir, "add", "shared.go")
	require.NoError(t, handleCommitMsg(msg2, zerolog.Nop()))

	second, err := os.ReadFile(msg2)
	require.NoError(t, err)
	assert.NotContains(t, string(second), "Chainloop-Trace-Sessions",
		"a session whose ranges are already committed must not be credited again")

	runGit(t, dir, "commit", "-F", msg2)
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	commits, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	require.Len(t, commits, 2)

	credited := map[string][]string{}
	for _, c := range commits {
		subject := strings.SplitN(c.Message, "\n", 2)[0]
		credited[subject] = c.SessionIDs
	}
	assert.Equal(t, []string{"sess-first"}, credited["feat: first"])
	assert.Empty(t, credited["chore: unrelated"], "the second commit belongs to no session")

	// The ranges themselves survive, because push-time enrichment needs them.
	assert.NotEmpty(t, store.LoadAILineAttribution("sess-first").Files["shared.go"])
}

// Two sessions in a row over the same file, neither having committed yet: the
// first one records its ranges and ends, then a second one edits the same file.
// Only the session that edited last may be credited — its edit rewrote the
// lines the first one wrote, and crediting both would attach a finished session
// to a commit, and to the pull request holding it, on the strength of work that
// no longer exists.
func TestCommitLifecycle_LaterSessionSupersedesFinishedOne(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	shared := filepath.Join(dir, "shared.go")

	// Explicit edit times: the wall clock does not reliably advance between two
	// calls on a host with a coarse clock, and which edit came last is the
	// whole point here.
	firstEdit := time.Now().UTC().Add(-time.Hour)

	// Session one edits the file, then ends without committing.
	require.NoError(t, os.WriteFile(shared, []byte("package main\n"), 0600))
	require.NoError(t, store.SaveSessionRecord(&state.SessionRecord{
		SessionID: "sess-first", Provider: providerClaudeCode, Active: true, StartedAt: state.NowTimestamp(),
	}))
	require.NoError(t, store.RecordLineRangesAt("sess-first", "shared.go", []aicodingsession.LineRange{{Start: 1, End: 1}}, firstEdit))
	setSessionActive(store, "sess-first", false, zerolog.Nop())

	// Session two edits the same file afterwards.
	require.NoError(t, os.WriteFile(shared, []byte("package main\n\nfunc main() {}\n"), 0600))
	require.NoError(t, store.SaveSessionRecord(&state.SessionRecord{
		SessionID: "sess-second", Provider: providerClaudeCode, Active: true, StartedAt: state.NowTimestamp(),
	}))
	require.NoError(t, store.RecordLineRangesAt("sess-second", "shared.go", []aicodingsession.LineRange{{Start: 3, End: 3}}, firstEdit.Add(time.Minute)))

	msg := filepath.Join(dir, "msg")
	require.NoError(t, os.WriteFile(msg, []byte("feat: shared\n"), 0600))
	runGit(t, dir, "add", "shared.go")
	require.NoError(t, handleCommitMsg(msg, zerolog.Nop()))

	trailer, err := os.ReadFile(msg)
	require.NoError(t, err)
	assert.Contains(t, string(trailer), "Chainloop-Trace-Sessions: sess-second")
	assert.NotContains(t, string(trailer), "sess-first", "the finished session's edit was overwritten")

	runGit(t, dir, "commit", "-F", msg)
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	commits, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	require.Len(t, commits, 1)
	assert.Equal(t, []string{"sess-second"}, commits[0].SessionIDs)
}

// A session committing its work in logical chunks has to keep credit for the
// files it has not staged yet.
func TestCommitLifecycle_PartialStagingKeepsCredit(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	for _, name := range []string{"a.go", "b.go"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("package main\n"), 0600))
		require.NoError(t, store.RecordLineRanges("sess-1", name, []aicodingsession.LineRange{{Start: 1, End: 1}}))
	}

	commitOne := func(t *testing.T, file, subject string) string {
		t.Helper()
		msg := filepath.Join(dir, "msg-"+file)
		require.NoError(t, os.WriteFile(msg, []byte(subject+"\n"), 0600))
		runGit(t, dir, "add", file)
		require.NoError(t, handleCommitMsg(msg, zerolog.Nop()))
		content, err := os.ReadFile(msg)
		require.NoError(t, err)
		runGit(t, dir, "commit", "-F", msg)
		require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

		return string(content)
	}

	assert.Contains(t, commitOne(t, "a.go", "feat: a"), "Chainloop-Trace-Sessions: sess-1")
	assert.Contains(t, commitOne(t, "b.go", "feat: b"), "Chainloop-Trace-Sessions: sess-1",
		"committing a.go must not retire the session's pending work on b.go")

	commits, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	require.Len(t, commits, 2)
	for _, c := range commits {
		assert.Equal(t, []string{"sess-1"}, c.SessionIDs)
	}
}

func TestHandlePostCommit_SkipsMergeCommit(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// Create a side branch with one commit, then merge it into main with --no-ff
	// to force a merge commit.
	runGit(t, dir, "checkout", "-b", "side")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "side.txt"), []byte("side"), 0600))
	runGit(t, dir, "add", "side.txt")
	runGit(t, dir, "commit", "-m", "side commit")
	runGit(t, dir, "checkout", "main")
	runGit(t, dir, "merge", "--no-ff", "-m", "merge side", "side")

	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	commits, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	assert.Empty(t, commits, "no CommitRecord should be saved for a merge commit")
}

func TestHandleCommitMsg_SkipsWhenMergeHeadPresent(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)

	// Plant ai-lines data so the hook would otherwise append a trailer.
	require.NoError(t, store.InitTraceDir())
	require.NoError(t, store.RecordLineRanges("session-x", "init.txt", []aicodingsession.LineRange{{Start: 1, End: 1}}))

	// Plant MERGE_HEAD to simulate a merge in progress.
	require.NoError(t, os.WriteFile(filepath.Join(gitDir, "MERGE_HEAD"), []byte("abc\n"), 0600))

	// Stage a change matching the ai-lines file so matchSessionsToFiles would match.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "init.txt"), []byte("changed"), 0600))
	cmd := exec.Command("git", "add", "init.txt")
	cmd.Dir = dir
	require.NoError(t, cmd.Run())

	msgPath := filepath.Join(dir, "COMMIT_EDITMSG")
	original := "merge: pulling in side\n"
	require.NoError(t, os.WriteFile(msgPath, []byte(original), 0600))

	require.NoError(t, handleCommitMsg(msgPath, zerolog.Nop()))

	got, err := os.ReadFile(msgPath)
	require.NoError(t, err)
	assert.Equal(t, original, string(got), "merge commit message should not get a trailer")
}

// TestRebaseLifecycle exercises the full attribution lifecycle across a rebase
// and a merge using a real git repo. It pins the end-to-end behavior the
// manual verification covers: rebased commits inherit attribution via the
// trailer, old SHA records become orphans that the pre-push filter drops, and
// merge commits never produce records at all.
func TestRebaseLifecycle(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	// detectBaseBranchGoGit looks for refs/remotes/origin/main, so plant it.
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")

	// Plant ai-lines for sess-1 against a.txt so the file-based path also
	// works as a fallback.
	require.NoError(t, store.RecordLineRanges("sess-1", "a.txt", []aicodingsession.LineRange{{Start: 1, End: 1}}))

	// --- 1. Original commit on a feature branch with the trailer. ---
	runGit(t, dir, "checkout", "-b", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0600))
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-m", "feat: add a\n\nChainloop-Trace-Sessions: sess-1\n")

	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	oldSHA := headSHA(t, dir)
	oldRecord := mustLoadRecord(t, store, oldSHA)
	require.Equal(t, []string{"sess-1"}, oldRecord.SessionIDs)

	// --- 2. Advance main with an unrelated commit, then cherry-pick the
	//        original commit on top — simulates rebase replay onto a moved
	//        base. The new commit has a different parent, hence a new SHA,
	//        but git preserves the message (and trailer) verbatim. ---
	runGit(t, dir, "checkout", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.txt"), []byte("main moved\n"), 0600))
	runGit(t, dir, "add", "main.txt")
	runGit(t, dir, "commit", "-m", "main: move forward")
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")

	runGit(t, dir, "checkout", "-b", "feature-rebased")
	runGit(t, dir, "cherry-pick", oldSHA)

	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	newSHA := headSHA(t, dir)
	require.NotEqual(t, oldSHA, newSHA, "cherry-pick should produce a different SHA")

	newRecord := mustLoadRecord(t, store, newSHA)
	assert.Equal(t, []string{"sess-1"}, newRecord.SessionIDs,
		"new SHA's record should inherit session IDs from the trailer")

	// Old record still on disk — orphan cleanup is the filter's job, not post-commit's.
	all, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	assert.Len(t, all, 2)

	// --- 3. The pre-push filter should drop the orphan and keep the new SHA. ---
	client := tracegit.NewGitClient()
	filtered := filterCurrentBranchCommits(client, dir, all, zerolog.Nop())
	require.Len(t, filtered, 1)
	assert.Equal(t, newSHA, filtered[0].SHA, "only the in-branch SHA should survive the filter")

	// --- 4. Create and merge a side branch — merge commit must not be recorded. ---
	runGit(t, dir, "checkout", "main")
	runGit(t, dir, "checkout", "-b", "side")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "s.txt"), []byte("side\n"), 0600))
	runGit(t, dir, "add", "s.txt")
	runGit(t, dir, "commit", "-m", "side: change")

	runGit(t, dir, "checkout", "feature-rebased")
	runGit(t, dir, "merge", "--no-ff", "-m", "merge side", "side")

	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	mergeSHA := headSHA(t, dir)
	_, err = os.Stat(filepath.Join(gitDir, "chainloop-trace", "commits", mergeSHA+".json"))
	assert.True(t, os.IsNotExist(err), "no record should exist for the merge commit")

	// --- 5. Filter again post-merge: still only the rebased SHA in evidence. ---
	all, err = store.LoadAllCommitRecords()
	require.NoError(t, err)
	filtered = filterCurrentBranchCommits(client, dir, all, zerolog.Nop())
	require.Len(t, filtered, 1)
	assert.Equal(t, newSHA, filtered[0].SHA)
}

// Amending an AI-assisted commit with a new message replaces the trailer, and
// post-commit finds nothing pending because the first commit already consumed
// the session's ranges. When commit-msg cannot see the amend (the handlers run
// outside git here, so git exports no author date), the post-rewrite hook is
// what carries the sessions over to the local record, so the pre-push still
// attests them.
func TestCommitLifecycle_AmendKeepsSessions(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n"), 0600))
	require.NoError(t, store.RecordLineRanges("sess-1", "a.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))

	commit := func(t *testing.T, subject string, extra ...string) {
		t.Helper()
		msg := filepath.Join(dir, "msg")
		require.NoError(t, os.WriteFile(msg, []byte(subject+"\n"), 0600))
		require.NoError(t, handleCommitMsg(msg, zerolog.Nop()))
		runGit(t, dir, append([]string{"commit", "-F", msg}, extra...)...)
		require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))
	}

	runGit(t, dir, "add", "a.go")
	commit(t, "fix: first message")
	oldSHA := headSHA(t, dir)
	require.Equal(t, []string{"sess-1"}, mustLoadRecord(t, store, oldSHA).SessionIDs)

	// The amend also stages a change that no session made.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n\n// human edit\n"), 0600))
	runGit(t, dir, "add", "a.go")
	commit(t, "fix: second message", "--amend")
	newSHA := headSHA(t, dir)
	require.NotEqual(t, oldSHA, newSHA)

	rec := mustLoadRecord(t, store, newSHA)
	require.Equal(t, "fix: second message", rec.Message, "commit-msg must not have added a trailer")
	require.Empty(t, rec.SessionIDs, "post-commit alone loses the session")

	require.NoError(t, handlePostRewrite(strings.NewReader(oldSHA+" "+newSHA+"\n"), zerolog.Nop()))

	rec = mustLoadRecord(t, store, newSHA)
	assert.Equal(t, []string{"sess-1"}, rec.SessionIDs, "the amended commit must keep the replaced commit's session")

	all, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	filtered := filterCurrentBranchCommits(tracegit.NewGitClient(), dir, all, zerolog.Nop())
	require.Len(t, filtered, 1)
	assert.Equal(t, newSHA, filtered[0].SHA)
}

// During an amend git exports the author date of HEAD to the hooks, and
// commit-msg uses it to copy HEAD's trailer into the new message: the amended
// commit still holds HEAD's lines. Git gives the hook no other sign of an
// amend done with -m. Any other commit, --allow-empty included, carries the
// current time.
func TestHandleCommitMsg_Amend(t *testing.T) {
	const (
		headDate   = "@1700000000 +0000"
		amendMsg   = "fix: second\n"
		headWithA  = "fix: first\n\nChainloop-Trace-Sessions: session-a\n"
		trailerOfA = "\nChainloop-Trace-Sessions: session-a\n"
	)

	cases := []struct {
		name       string
		headMsg    string
		authorDate string // empty unsets GIT_AUTHOR_DATE
		stage      bool
		aiEdit     bool // stage an AI edit of session-b
		msg        string
		want       string
	}{
		{
			name:       "amend copies the trailer of HEAD",
			headMsg:    "fix: first\n\nChainloop-Trace-Sessions: session-a, session-b\n",
			authorDate: headDate,
			msg:        amendMsg,
			want:       amendMsg + "\nChainloop-Trace-Sessions: session-a, session-b\n",
		},
		{
			name:       "amend with staged changes copies the trailer of HEAD",
			headMsg:    headWithA,
			authorDate: headDate,
			stage:      true,
			msg:        amendMsg,
			want:       amendMsg + trailerOfA,
		},
		{
			name:       "amend with a staged AI edit joins both sessions",
			headMsg:    headWithA,
			authorDate: headDate,
			stage:      true,
			aiEdit:     true,
			msg:        amendMsg,
			want:       amendMsg + "\nChainloop-Trace-Sessions: session-a, session-b\n",
		},
		{
			name:       "allow-empty commit does not get the trailer of HEAD",
			headMsg:    headWithA,
			authorDate: "@1790000000 +0200",
			msg:        amendMsg,
			want:       amendMsg,
		},
		{
			name:    "no author date from git does not copy the trailer",
			headMsg: headWithA,
			msg:     amendMsg,
			want:    amendMsg,
		},
		{
			name:       "author date in another format does not copy the trailer",
			headMsg:    headWithA,
			authorDate: "2023-11-14T22:13:20Z",
			msg:        amendMsg,
			want:       amendMsg,
		},
		{
			name:       "amend of a commit with no trailer leaves the message alone",
			headMsg:    "fix: first\n",
			authorDate: headDate,
			msg:        amendMsg,
			want:       amendMsg,
		},
		{
			name:       "amend keeps a trailer the user wrote",
			headMsg:    headWithA,
			authorDate: headDate,
			msg:        "fix: second\n\nChainloop-Trace-Sessions: session-b\n",
			want:       "fix: second\n\nChainloop-Trace-Sessions: session-b\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, gitDir := initGitRepo(t)
			store := state.NewGitStore(gitDir)
			require.NoError(t, store.InitTraceDir())

			t.Setenv("GIT_AUTHOR_DATE", headDate)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n"), 0600))
			runGit(t, dir, "add", "a.go")
			runGit(t, dir, "commit", "-m", tc.headMsg)

			if tc.stage {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\n\nfunc main() {}\n"), 0600))
				runGit(t, dir, "add", "a.go")
			}
			if tc.aiEdit {
				require.NoError(t, store.RecordLineRanges(sessionB, "a.go", []aicodingsession.LineRange{{Start: 3, End: 3}}))
			}

			// Set after the git calls above, as git sets it for the hook.
			if tc.authorDate == "" {
				require.NoError(t, os.Unsetenv("GIT_AUTHOR_DATE"))
			} else {
				t.Setenv("GIT_AUTHOR_DATE", tc.authorDate)
			}

			msg := filepath.Join(dir, "msg")
			require.NoError(t, os.WriteFile(msg, []byte(tc.msg), 0600))
			require.NoError(t, handleCommitMsg(msg, zerolog.Nop()))

			got, err := os.ReadFile(msg)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))
		})
	}
}

func TestHandlePostRewrite(t *testing.T) {
	const (
		oldSHA     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		otherSHA   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		newSHA     = "cccccccccccccccccccccccccccccccccccccccc"
		unknownSHA = "dddddddddddddddddddddddddddddddddddddddd"
	)

	cases := []struct {
		name     string
		records  []*state.CommitRecord
		input    string
		want     []string
		noRecord bool
	}{
		{
			name: "amend carries the old sessions over",
			records: []*state.CommitRecord{
				{SHA: oldSHA, SessionIDs: []string{sessionA}},
				{SHA: newSHA},
			},
			input: oldSHA + " " + newSHA + "\n",
			want:  []string{sessionA},
		},
		{
			name: "squash unions the sessions of every replaced commit",
			records: []*state.CommitRecord{
				{SHA: oldSHA, SessionIDs: []string{sessionB}},
				{SHA: otherSHA, SessionIDs: []string{sessionA}},
				{SHA: newSHA, SessionIDs: []string{sessionB}},
			},
			input: oldSHA + " " + newSHA + "\n" + otherSHA + " " + newSHA + " extra-info\n",
			want:  []string{sessionA, sessionB},
		},
		{
			name: "unknown old commit leaves the new record alone",
			records: []*state.CommitRecord{
				{SHA: newSHA, SessionIDs: []string{sessionA}},
			},
			input: unknownSHA + " " + newSHA + "\n",
			want:  []string{sessionA},
		},
		{
			name: "no record for the new commit is not created",
			records: []*state.CommitRecord{
				{SHA: oldSHA, SessionIDs: []string{sessionA}},
			},
			input:    oldSHA + " " + newSHA + "\n",
			noRecord: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, gitDir := initGitRepo(t)
			store := state.NewGitStore(gitDir)
			require.NoError(t, store.InitTraceDir())
			for _, r := range tc.records {
				require.NoError(t, store.SaveCommitRecord(r))
			}

			require.NoError(t, handlePostRewrite(strings.NewReader(tc.input), zerolog.Nop()))

			all, err := store.LoadAllCommitRecords()
			require.NoError(t, err)
			var got *state.CommitRecord
			for _, r := range all {
				if r.SHA == newSHA {
					got = r
				}
			}
			if tc.noRecord {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, tc.want, got.SessionIDs)
		})
	}
}

// headSHA returns the SHA of HEAD in dir.
func headSHA(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	require.NoError(t, err)

	return strings.TrimSpace(string(out))
}

// mustLoadRecord reads the CommitRecord for sha and fails the test if it doesn't exist.
func mustLoadRecord(t *testing.T, store *state.Store, sha string) *state.CommitRecord {
	t.Helper()
	all, err := store.LoadAllCommitRecords()
	require.NoError(t, err)
	for _, r := range all {
		if r.SHA == sha {
			return r
		}
	}
	require.Failf(t, "no CommitRecord found", "sha %s", sha)

	return nil
}

func TestCommitDescriptions(t *testing.T) {
	t.Run("includes first line of message", func(t *testing.T) {
		commits := []*state.CommitRecord{
			{SHA: "abc123", Message: "Implement hello world app"},
			{SHA: "def456", Message: "Add credit header"},
		}
		descs := commitDescriptions(commits)
		assert.Equal(t, []string{
			"abc123 Implement hello world app",
			"def456 Add credit header",
		}, descs)
	})

	t.Run("uses only first line for multi-line messages", func(t *testing.T) {
		commits := []*state.CommitRecord{
			{SHA: "abc123", Message: "First line\n\nMore details here"},
		}
		descs := commitDescriptions(commits)
		assert.Equal(t, []string{"abc123 First line"}, descs)
	})
}

// TestPushRebasePushPreservesAIAttribution is the end-to-end regression test
// for PFM-5878. The scenario it captures, in order:
//
//  1. AI session edits a file (ai-lines recorded for sess-1).
//  2. User commits (commit-msg appends the trailer; post-commit fires).
//  3. User pushes — runTracePush attests with AI attribution; the post-push
//     wipe + GC must preserve commits/ and ai-lines/ because they're the only
//     things tying a future rebase replay back to the original session.
//  4. origin advances on main (a different change pushed elsewhere).
//  5. Feature branch is rebased onto the new origin/main. Each replayed
//     commit's post-commit hook reads the trailer and writes a fresh
//     CommitRecord under the new SHA.
//  6. User force-pushes — runTracePush must produce a second attestation
//     where main.go is again attributed to AI (line ranges + sessionID
//     intact), not silently flipped to human.
//
// The test exercises the same code paths the real hooks invoke, but skips
// the actual attestation executor (no Chainloop control plane required).
// Instead it asserts the inputs and outputs of attribution.Enrich after
// the rebase, which is the single point where the bug manifests.
func TestPushRebasePushPreservesAIAttribution(t *testing.T) {
	dir, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	const sessionID = "5f3b6dd7-f6ca-4639-a65c-493a12cd2844"

	// --- 0. Establish hello.go on main first so the AI commit's diff truly
	//        shows it as a deletion (not just an absent file on a side branch). ---
	require.NoError(t, os.WriteFile(filepath.Join(dir, "hello.go"), []byte("a\nb\nc\nd\ne\nf\ng\n"), 0600))
	runGit(t, dir, "add", "hello.go")
	runGit(t, dir, "commit", "-m", "preexisting hello.go")
	// detectBaseBranchGoGit looks for refs/remotes/origin/main; plant it.
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")

	// --- 1. AI-edits main.go and records line ranges (one AI line at line 1). ---
	// The agent hook would do this in production via state.RecordLineRanges.
	require.NoError(t, store.RecordLineRanges(sessionID, "main.go", []aicodingsession.LineRange{{Start: 1, End: 1}}))
	require.NoError(t, store.SaveSessionRecord(&state.SessionRecord{
		SessionID: sessionID, Provider: "claude", Active: true, StartedAt: state.NowTimestamp(),
	}))

	// --- 2. Author the AI commit on a feature branch. main.go is created
	//        with 8 lines (1 AI + 7 human); hello.go is deleted. The trailer
	//        binds the commit to sessionID across rebases. ---
	runGit(t, dir, "checkout", "-b", "feature")
	require.NoError(t, os.Remove(filepath.Join(dir, "hello.go")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("ai-line-1\nh1\nh2\nh3\nh4\nh5\nh6\nh7\n"), 0600))
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "feat: switch to main\n\nChainloop-Trace-Sessions: "+sessionID+"\n")
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	preRebaseSHA := headSHA(t, dir)

	// Sanity: pre-rebase Enrich attributes main.go to AI.
	preChanges := buildSessionCodeChanges(t, store, dir, preRebaseSHA, sessionID)
	require.NotZero(t, preChanges.AILinesAdded, "pre-rebase: main.go must be attributed to AI")
	require.Equal(t, 1, preChanges.AILinesAdded, "pre-rebase: only the line covered by ai-lines is AI")
	requireFileAttribution(t, preChanges, "main.go", trace.AttributionAI, []string{sessionID})
	requireFileAttribution(t, preChanges, "hello.go", trace.AttributionHuman, nil)

	// --- 3. Simulate the post-push wipe + reachability GC that runs at the
	//        end of runTracePush. ai-lines/ and commits/ for sessionID must
	//        survive because the SHA is reachable from feature. ---
	require.NoError(t, store.WipeTraceDir())
	gitClient := tracegit.NewGitClient()
	liveSHAs, err := gitClient.LocalReachableSHAs(dir)
	require.NoError(t, err)
	require.NotEmpty(t, liveSHAs, "post-push GC must see reachable SHAs")
	require.NoError(t, store.GCOrphans(liveSHAs))

	require.NotEmpty(t, store.LoadAILineAttribution(sessionID).Files,
		"post-push: ai-lines for the live session must survive the wipe + GC")

	// --- 4. origin/main advances with an unrelated commit. ---
	runGit(t, dir, "checkout", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("upstream change\n"), 0600))
	runGit(t, dir, "add", "unrelated.txt")
	runGit(t, dir, "commit", "-m", "main: upstream change")
	runGit(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")

	// --- 5. Rebase the feature branch onto the new main. Cherry-pick is the
	//        deterministic stand-in for `git rebase` — same effect on hooks
	//        (post-commit fires per replayed commit) and same trailer
	//        preservation. ---
	runGit(t, dir, "checkout", "-b", "feature-rebased")
	runGit(t, dir, "cherry-pick", preRebaseSHA)
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))

	postRebaseSHA := headSHA(t, dir)
	require.NotEqual(t, preRebaseSHA, postRebaseSHA, "rebase must produce a new SHA")

	postRec := mustLoadRecord(t, store, postRebaseSHA)
	require.Equal(t, []string{sessionID}, postRec.SessionIDs,
		"post-rebase CommitRecord must inherit sessionID from the trailer")

	// --- 6. Push 2: the second attestation must again attribute main.go to AI. ---
	postChanges := buildSessionCodeChanges(t, store, dir, postRebaseSHA, sessionID)
	require.Equal(t, 1, postChanges.AILinesAdded,
		"PFM-5878 regression: post-rebase attribution must match pre-rebase, not flip to human")
	require.Equal(t, preChanges.LinesAdded, postChanges.LinesAdded, "diff size must be stable across rebase")
	require.Equal(t, preChanges.LinesRemoved, postChanges.LinesRemoved)
	requireFileAttribution(t, postChanges, "main.go", trace.AttributionAI, []string{sessionID})
	requireFileAttribution(t, postChanges, "hello.go", trace.AttributionHuman, nil)
}

// buildSessionCodeChanges runs the same diff-and-enrich pipeline runTracePush
// uses for one session: aggregate the session's commits via
// CodeChangesForCommits, then layer on AI line attribution from ai-lines/.
// Returns the resulting CodeChanges so the caller can assert on it.
func buildSessionCodeChanges(t *testing.T, store *state.Store, dir, sha, sessionID string) *aicodingsession.CodeChanges {
	t.Helper()
	client := tracegit.NewGitClient()
	cc, err := client.CodeChangesForCommits(dir, []string{sha})
	require.NoError(t, err)
	commits := []*state.CommitRecord{{SHA: sha, SessionIDs: []string{sessionID}}}
	got := sessionCodeChanges(client, dir, sessionID, commits, loadLedgers(store, zerolog.Nop()), newLineCache(client, dir, zerolog.Nop()), func(string) bool { return false }, zerolog.Nop())
	require.NotNil(t, got)
	require.Equal(t, cc.LinesAdded, got.LinesAdded)

	return got
}

// requireFileAttribution finds path in changes.Files and asserts attribution
// + sessionIDs match. wantSessionIDs may be nil when no session owns the file.
func requireFileAttribution(t *testing.T, changes *aicodingsession.CodeChanges, path, wantAttr string, wantSessionIDs []string) {
	t.Helper()
	for _, f := range changes.Files {
		if f.Path != path {
			continue
		}
		assert.Equal(t, wantAttr, f.Attribution, "attribution for %s", path)
		assert.Equal(t, wantSessionIDs, f.SessionIDs, "session IDs for %s", path)

		return
	}
	require.Failf(t, "file not found in CodeChanges", "%s (got %v)", path, changes.Files)
}

// sessionLogEntry is the subset of a logAttestedSessions log line under test.
type sessionLogEntry struct {
	Session string `json:"session"`
	Message string `json:"message"`
}

func TestLogAttestedSessions(t *testing.T) {
	// Deliberately not testOrgName: an organization that differs from the one
	// used elsewhere, and that changes under escaping, proves the logged URL
	// is built from the argument rather than from any incidental value.
	const (
		orgName    = "acme corp"
		orgInPath  = "acme%20corp"
		sessionURL = testDashboardURL + "/u/" + orgInPath + "/sessions/"
		linkPrefix = "Coding Session Available at "
	)

	testCases := []struct {
		name           string
		uiDashboardURL string
		orgName        string
		sessionIDs     []string
		want           []sessionLogEntry
	}{
		{
			name:           "one line per session, each linked to the given org",
			uiDashboardURL: testDashboardURL,
			orgName:        orgName,
			sessionIDs:     []string{testSessionID, "ses_2"},
			want: []sessionLogEntry{
				{Message: linkPrefix + sessionURL + testSessionID},
				{Message: linkPrefix + sessionURL + "ses_2"},
			},
		},
		{
			name:           "no dashboard still confirms the session, without a link",
			uiDashboardURL: "",
			orgName:        orgName,
			sessionIDs:     []string{testSessionID},
			want:           []sessionLogEntry{{Session: testSessionID, Message: "Coding session attested"}},
		},
		{
			name:           "no sessions logs nothing",
			uiDashboardURL: testDashboardURL,
			orgName:        orgName,
			sessionIDs:     nil,
			want:           nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := zerolog.New(&buf).Level(zerolog.InfoLevel)

			gotLinks := logAttestedSessions(log, tc.uiDashboardURL, tc.orgName, tc.sessionIDs)

			// The returned links are what gets handed to the agent hook, so
			// they must match the links that were logged, and nothing is
			// returned when there is no dashboard to link to.
			wantLinks := []string{}
			for _, w := range tc.want {
				if link, found := strings.CutPrefix(w.Message, linkPrefix); found {
					wantLinks = append(wantLinks, link)
				}
			}
			assert.Equal(t, wantLinks, gotLinks)

			var got []sessionLogEntry
			for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
				if line == "" {
					continue
				}
				var entry sessionLogEntry
				require.NoError(t, json.Unmarshal([]byte(line), &entry))
				got = append(got, entry)
			}

			assert.Equal(t, tc.want, got)
		})
	}
}
