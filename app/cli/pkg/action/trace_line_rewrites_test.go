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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tracegit "github.com/chainloop-dev/chainloop/app/cli/internal/trace/git"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/state"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tests below follow R-007 of spec issue-3639: the AI/human split
// survives a rename, an amend, a rebase, and a squash in the same clone.

// rewrite runs a git command that rewrites commits, and then the hooks that
// git runs for it: commit-msg and post-commit for the new HEAD commit, and
// post-rewrite with the old commits that it replaced.
func (r *lineRepo) rewrite(subject string, olds []string, args ...string) {
	r.t.Helper()
	msg := filepath.Join(r.t.TempDir(), "msg")
	require.NoError(r.t, os.WriteFile(msg, []byte(subject+"\n"), 0600))
	require.NoError(r.t, handleCommitMsg(msg, zerolog.Nop()))
	runGit(r.t, r.dir, append(args, "-F", msg)...)
	require.NoError(r.t, handlePostCommit(r.t.Context(), zerolog.Nop()))

	head := headSHA(r.t, r.dir)
	var pairs strings.Builder
	for _, old := range olds {
		pairs.WriteString(old + " " + head + "\n")
	}
	require.NoError(r.t, handlePostRewrite(strings.NewReader(pairs.String()), zerolog.Nop()))
}

// An amend that replaces the message drops the trailer. The split stays, also
// for a human line that the amend adds.
func TestLineAttribution_SurvivesAmend(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", "one\ntwo\nthree\n")
	r.commit("feat: a", "a.go")
	old := headSHA(t, r.dir)

	r.humanWrite("a.go", "one\ntwo\nthree\nby hand\n")
	runGit(t, r.dir, "add", "a.go")
	r.rewrite("feat: a, reworded", []string{old}, "commit", "--amend")

	got := r.push()
	require.Contains(t, got, lineSession)
	assert.Equal(t, lineSplit{aiAdded: 3, humanAdded: 1}, fileSplitOf(t, got[lineSession].changes, "a.go"))
	assert.Equal(t, []string{headSHA(t, r.dir)}, got[lineSession].commits, "the old commit is gone")
}

// A rebase onto a branch that moved on replays the commits of the session.
func TestLineAttribution_SurvivesRebase(t *testing.T) {
	r := newLineRepo(t)

	runGit(t, r.dir, "checkout", "-b", "feature")
	r.agentWrite(lineSession, "a.go", "one\ntwo\nthree\n")
	r.humanWrite("a.go", "one\ntwo\nthree\nby hand\n")
	r.commit("feat: a", "a.go")
	old := headSHA(t, r.dir)

	runGit(t, r.dir, "checkout", "main")
	r.humanWrite("upstream.txt", "upstream\n")
	r.commit("chore: upstream", "upstream.txt")
	runGit(t, r.dir, "checkout", "feature")
	runGit(t, r.dir, "rebase", "main")
	require.NoError(t, handlePostCommit(t.Context(), zerolog.Nop()))
	require.NoError(t, handlePostRewrite(strings.NewReader(old+" "+headSHA(t, r.dir)+"\n"), zerolog.Nop()))

	assert.Equal(t, lineSplit{aiAdded: 3, humanAdded: 1}, fileSplitOf(t, r.sessionChanges(lineSession), "a.go"))
}

// A squash of two commits of the session keeps the split of both.
func TestLineAttribution_SurvivesSquash(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", "one\ntwo\nthree\n")
	r.commit("feat: a", "a.go")
	first := headSHA(t, r.dir)

	r.agentWrite(lineSession, "b.go", "four\nfive\n")
	r.humanWrite("a.go", "one\nTWO\nthree\n")
	r.commit("feat: b", "a.go", "b.go")
	second := headSHA(t, r.dir)

	runGit(t, r.dir, "reset", "--soft", "HEAD~2")
	r.rewrite("feat: a and b", []string{first, second}, "commit")

	got := r.push()
	require.Contains(t, got, lineSession)
	assert.Equal(t, lineSplit{aiAdded: 2, humanAdded: 1}, fileSplitOf(t, got[lineSession].changes, "a.go"))
	assert.Equal(t, lineSplit{aiAdded: 2}, fileSplitOf(t, got[lineSession].changes, "b.go"))
}

// A rename inside an amend of the session's commit keeps the AI lines under
// the new path. The amended commit creates the new file from its parent, so
// its diff has no old path; the commit record carries the rename.
func TestLineAttribution_SurvivesAmendRename(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", content(numbered("ai", 5)))
	r.commit("feat: a", "a.go")
	old := headSHA(t, r.dir)

	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.rewrite("feat: a, renamed", []string{old}, "commit", "--amend")

	got := r.push()
	require.Contains(t, got, lineSession)
	assert.Equal(t, lineSplit{aiAdded: 5}, fileSplitOf(t, got[lineSession].changes, "b.go"))
	assert.Equal(t, []string{headSHA(t, r.dir)}, got[lineSession].commits, "the old commit is gone")
}

// A rename of the session's file inside a squash keeps the AI lines of the
// file that the squashed commit now creates.
func TestLineAttribution_SurvivesSquashRename(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", content(numbered("ai", 5)))
	r.commit("feat: a", "a.go")
	first := headSHA(t, r.dir)

	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.commit("refactor: rename", "b.go")
	second := headSHA(t, r.dir)

	runGit(t, r.dir, "reset", "--soft", "HEAD~2")
	r.rewrite("feat: a and rename", []string{first, second}, "commit")

	got := r.push()
	require.Contains(t, got, lineSession)
	assert.Equal(t, lineSplit{aiAdded: 5}, fileSplitOf(t, got[lineSession].changes, "b.go"))
}

// A human change to a file that a rename inside an amend renamed still
// replaces the AI lines and joins the session, as it does without the amend.
func TestLineAttribution_ChangeAfterAmendRename(t *testing.T) {
	r := newLineRepo(t)

	lines := numbered("ai", 5)
	r.agentWrite(lineSession, "a.go", content(lines))
	r.commit("feat: a", "a.go")
	old := headSHA(t, r.dir)

	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.rewrite("feat: a, renamed", []string{old}, "commit", "--amend")
	r.push()

	lines[1] = "by hand"
	r.humanWrite("b.go", content(lines))
	r.commit("fix: by hand", "b.go")
	human := headSHA(t, r.dir)

	got := r.push()
	require.Contains(t, got, lineSession, "the session is sent again")
	assert.Equal(t, lineSplit{aiAdded: 4, humanAdded: 1}, fileSplitOf(t, got[lineSession].changes, "b.go"))
	assert.Contains(t, got[lineSession].commits, human)
}

// A human rename of a file of the session, before the push, keeps the AI
// lines of the file.
func TestLineAttribution_RenameBeforePush(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", content(numbered("ai", 5)))
	r.commit("feat: a", "a.go")
	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.commit("refactor: rename", "b.go")

	assert.Equal(t, lineSplit{aiAdded: 5}, fileSplitOf(t, r.sessionChanges(lineSession), "a.go"))
}

// A human change to a renamed file of the session, after the push, replaces
// the AI lines and joins the session, as it does without the rename (R-004,
// R-010).
func TestLineAttribution_ChangeAfterRename(t *testing.T) {
	testCases := []struct {
		name string
		// sameCommit renames and changes the file in one commit.
		sameCommit bool
		// pushRename pushes the rename before the change.
		pushRename bool
	}{
		{name: "rename and change in two commits"},
		{name: "rename and change in one commit", sameCommit: true},
		{name: "rename pushed before the change", pushRename: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := newLineRepo(t)

			lines := numbered("ai", 5)
			r.agentWrite(lineSession, "a.go", content(lines))
			r.commit("feat: a", "a.go")
			r.push()

			runGit(t, r.dir, "mv", "a.go", "b.go")
			if !tc.sameCommit {
				r.commit("refactor: rename", "b.go")
			}
			if tc.pushRename {
				assert.Empty(t, r.push(), "a rename alone changes no line")
			}
			lines[1] = "by hand"
			r.humanWrite("b.go", content(lines))
			r.commit("fix: by hand", "b.go")
			human := headSHA(t, r.dir)

			got := r.push()
			require.Contains(t, got, lineSession, "the session is sent again")
			assert.Equal(t, lineSplit{aiAdded: 4, humanAdded: 1}, fileSplitOf(t, got[lineSession].changes, "a.go"))
			assert.Contains(t, got[lineSession].commits, human)
		})
	}
}

// An agent that renames a file of a human and changes one line of it wrote
// that one line only, and removed the line that it replaced.
func TestLineAttribution_AgentRenamesHumanFile(t *testing.T) {
	r := newLineRepo(t)

	lines := numbered("h", 5)
	r.humanWrite("h.go", content(lines))
	r.commit("feat: h", "h.go")

	r.shellWrite(lineSession, func() {
		runGit(t, r.dir, "mv", "h.go", "g.go")
		lines[2] = "agent"
		r.humanWrite("g.go", content(lines))
	})
	r.commit("refactor: g", "g.go")

	assert.Equal(t, lineSplit{aiAdded: 1, aiRemoved: 1}, fileSplitOf(t, r.sessionChanges(lineSession), "g.go"))
}

// A human commit that replaces a line that an earlier joined commit added
// joins the session, also when a commit renamed the file in between.
func TestLineAttribution_ChainedJoinAfterRename(t *testing.T) {
	r := newLineRepo(t)

	lines := numbered("ai", 5)
	r.agentWrite(lineSession, "a.go", content(lines))
	r.commit("feat: a", "a.go")
	r.push()

	lines[1] = "first by hand"
	r.humanWrite("a.go", content(lines))
	r.commit("fix: first", "a.go")
	require.Contains(t, r.push(), lineSession)

	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.commit("refactor: rename", "b.go")
	r.push()

	lines[1] = "second by hand"
	r.humanWrite("b.go", content(lines))
	r.commit("fix: second", "b.go")
	second := headSHA(t, r.dir)

	got := r.push()
	require.Contains(t, got, lineSession, "the session is sent again")
	assert.Equal(t, lineSplit{aiAdded: 4, humanAdded: 1}, fileSplitOf(t, got[lineSession].changes, "a.go"))
	assert.Contains(t, got[lineSession].commits, second)
}

// failingRenamesClient fails to read the renames.
type failingRenamesClient struct {
	tracegit.Client
}

func (failingRenamesClient) Renames(string, string, string) (map[string]string, error) {
	return nil, errors.New("read failed")
}

// renamesClient returns the same rename map for every pair, and counts the
// calls, so tests can see how many pairs the hook actually processed.
type renamesClient struct {
	tracegit.Client
	renames map[string]string
	calls   int
}

func (c *renamesClient) Renames(string, string, string) (map[string]string, error) {
	c.calls++

	return c.renames, nil
}

// A commit that changes a renamed file, when the renames cannot be read, is
// reported, so that the push keeps it untracked and reads it again.
func TestScanReplacements_ReportsFailedRenames(t *testing.T) {
	r := newLineRepo(t)

	r.agentWrite(lineSession, "a.go", content(numbered("ai", 3)))
	r.commit("feat: a", "a.go")
	r.push()
	runGit(t, r.dir, "mv", "a.go", "b.go")
	r.commit("refactor: rename", "b.go")
	r.push()
	r.humanWrite("b.go", "changed\n")
	r.commit("fix: by hand", "b.go")
	human := headSHA(t, r.dir)

	records, err := r.store.LoadAllCommitRecords()
	require.NoError(t, err)
	client := failingRenamesClient{Client: tracegit.NewGitClient()}
	_, failed := scanReplacements(client, r.store, r.dir, records, loadLedgers(r.store, zerolog.Nop()), zerolog.Nop())

	assert.Equal(t, map[string]bool{human: true}, failed)
}

// rewrittenOldPaths deduplicates the old paths of a destination across
// old commits and caps them at maxOldPathsPerDestination, so a long
// rewrite history cannot grow the rename work without bound.
func TestRewrittenOldPaths(t *testing.T) {
	t.Run("deduplicates old paths across old commits", func(t *testing.T) {
		client := &renamesClient{Client: tracegit.NewGitClient(), renames: map[string]string{"a.go": "b.go"}}
		bySHA := map[string]*state.CommitRecord{
			"old1": {SHA: "old1", RenamedFrom: map[string][]string{"b.go": {"c.go"}}},
			"old2": {SHA: "old2", RenamedFrom: map[string][]string{"b.go": {"c.go", "d.go"}}},
		}

		got := rewrittenOldPaths(client, ".", "new", []string{"old1", "old2"}, bySHA, zerolog.Nop())

		assert.Equal(t, []string{"a.go", "c.go", "d.go"}, got["b.go"])
	})

	t.Run("caps old paths at the limit, deterministically", func(t *testing.T) {
		renames := make(map[string]string, maxOldPathsPerDestination+3)
		for i := range maxOldPathsPerDestination + 3 {
			renames[fmt.Sprintf("old-%02d.go", i)] = "new.go"
		}
		client := &renamesClient{Client: tracegit.NewGitClient(), renames: renames}

		got := rewrittenOldPaths(client, ".", "new", []string{"old"}, nil, zerolog.Nop())

		require.Len(t, got["new.go"], maxOldPathsPerDestination)
		// The rename map is walked in sorted key order, so the kept aliases
		// are the lexicographically first ones, every run.
		var want []string
		for i := range maxOldPathsPerDestination {
			want = append(want, fmt.Sprintf("old-%02d.go", i))
		}
		assert.Equal(t, want, got["new.go"])
	})

	t.Run("caps renames processed per pair", func(t *testing.T) {
		renames := make(map[string]string, maxRenamesPerPair+3)
		for i := range maxRenamesPerPair + 3 {
			renames[fmt.Sprintf("old-%d.go", i)] = fmt.Sprintf("new-%d.go", i)
		}
		client := &renamesClient{Client: tracegit.NewGitClient(), renames: renames}

		got := rewrittenOldPaths(client, ".", "new", []string{"old"}, nil, zerolog.Nop())

		total := 0
		for _, olds := range got {
			total += len(olds)
		}
		assert.LessOrEqual(t, total, maxRenamesPerPair)
	})
}

// mergeRenamedFrom unions two capped maps without growing a destination past
// maxOldPathsPerDestination, and keeps the result sorted and deduplicated.
func TestMergeRenamedFrom(t *testing.T) {
	t.Run("unions and deduplicates", func(t *testing.T) {
		got := mergeRenamedFrom(
			map[string][]string{"b.go": {"a.go", "c.go"}},
			map[string][]string{"b.go": {"c.go", "d.go"}, "e.go": {"f.go"}},
		)

		assert.Equal(t, map[string][]string{
			"b.go": {"a.go", "c.go", "d.go"},
			"e.go": {"f.go"},
		}, got)
	})

	t.Run("caps a destination at the limit", func(t *testing.T) {
		existing := map[string][]string{}
		extra := map[string][]string{}
		for i := range maxOldPathsPerDestination + 3 {
			existing["new.go"] = append(existing["new.go"], fmt.Sprintf("old-%d.go", i))
		}
		for i := range maxOldPathsPerDestination + 3 {
			extra["new.go"] = append(extra["new.go"], fmt.Sprintf("extra-%d.go", i))
		}

		got := mergeRenamedFrom(existing, extra)

		require.Len(t, got["new.go"], maxOldPathsPerDestination)
		// Existing entries are added first, in order, so the kept aliases
		// are the first maxOldPathsPerDestination of them, returned sorted.
		var want []string
		for i := range maxOldPathsPerDestination {
			want = append(want, fmt.Sprintf("old-%d.go", i))
		}
		slices.Sort(want)
		assert.Equal(t, want, got["new.go"])
	})

	t.Run("empty maps give nil", func(t *testing.T) {
		assert.Nil(t, mergeRenamedFrom(nil, nil))
	})
}

// handlePostRewrite deduplicates (old, new) pairs and stops after
// maxRewriteMappings distinct pairs, so a long input cannot grow the
// rename work without bound.
func TestHandlePostRewrite_DeduplicatesAndCapsMappings(t *testing.T) {
	_, gitDir := initGitRepo(t)
	store := state.NewGitStore(gitDir)
	require.NoError(t, store.InitTraceDir())

	const newSHA = "cccccccccccccccccccccccccccccccccccccccc"
	require.NoError(t, store.SaveCommitRecord(&state.CommitRecord{SHA: newSHA}))

	var input strings.Builder
	for i := range maxRewriteMappings + 5 {
		oldSHA := fmt.Sprintf("old-%d", i)
		require.NoError(t, store.SaveCommitRecord(&state.CommitRecord{
			SHA:        oldSHA,
			SessionIDs: []string{fmt.Sprintf("session-%d", i)},
		}))
		fmt.Fprintf(&input, "%s %s\n", oldSHA, newSHA)
	}
	// A duplicate of the first pair must not add a second old commit.
	input.WriteString("old-0 " + newSHA + "\n")

	require.NoError(t, handlePostRewrite(strings.NewReader(input.String()), zerolog.Nop()))

	rec := mustLoadRecord(t, store, newSHA)
	require.Len(t, rec.SessionIDs, maxRewriteMappings, "only the first maxRewriteMappings distinct pairs are carried over")
	assert.Equal(t, "session-0", rec.SessionIDs[0])
	assert.NotContains(t, rec.SessionIDs, fmt.Sprintf("session-%d", maxRewriteMappings))
}
