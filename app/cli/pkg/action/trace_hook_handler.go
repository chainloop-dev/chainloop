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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chainloop-dev/chainloop/app/cli/internal/repositoryconfig"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/attribution"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/config"
	tracegit "github.com/chainloop-dev/chainloop/app/cli/internal/trace/git"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/pointer"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/providers"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/spec"
	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/state"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials/aicodingsession"
	"github.com/rs/zerolog"
)

// HandleCommitMsgHook appends a Chainloop-Trace-Sessions trailer to the commit
// message when AI sessions have modified files staged for commit, or when the
// commit amends one that has the trailer.
// Errors are logged but never returned (to avoid blocking commits).
func HandleCommitMsgHook(_ context.Context, msgFilePath string, log zerolog.Logger) error {
	if err := handleCommitMsg(msgFilePath, log); err != nil {
		log.Debug().Err(err).Msg("commit-msg hook failed")
	}

	return nil
}

func handleCommitMsg(msgFilePath string, log zerolog.Logger) error {
	gitDir, repoRoot, err := tracegit.FindGitDirAndRoot()
	if err != nil {
		return err
	}

	log.Debug().Str("git_dir", gitDir).Msg("commit-msg hook invoked")

	// Skip merge commits — their content is already attributed in the
	// merged-in branch's commits.
	if tracegit.IsMergeInProgress(gitDir) {
		log.Debug().Msg("merge in progress, skipping trailer")

		return nil
	}

	client := tracegit.NewGitClient()

	// An amend with a new message replaces HEAD's trailer, and its sessions
	// cannot be matched again because HEAD already consumed their pending
	// ranges. The amended commit still holds HEAD's lines, so HEAD's trailer
	// is kept.
	var sessionIDs []string
	if isAmendOfHead(client, repoRoot) {
		_, headMsg, err := client.CommitHeadInfo(repoRoot)
		if err != nil {
			return fmt.Errorf("get HEAD commit: %w", err)
		}

		sessionIDs = state.ParseSessionIDsFromTrailer(headMsg)
		log.Debug().Strs("session_ids", sessionIDs).Msg("amending HEAD, keeping its trace sessions")
	}

	store := state.NewRepoStore(gitDir, repoRoot)
	stagedFiles, err := client.StagedFiles(repoRoot)
	if err != nil {
		return fmt.Errorf("get staged files: %w", err)
	}

	if err := checkpointActiveShellAttribution(store, repoRoot, stagedFiles); err != nil {
		log.Debug().Err(err).Msg("commit-msg: checkpoint active shell attribution failed")
	}

	attrs, err := store.LoadAllAILineAttributions()
	if err != nil {
		return fmt.Errorf("load AI line attributions: %w", err)
	}
	if len(attrs) > 0 {
		sessionIDs = mergeSessionIDs(sessionIDs, matchSessionsToFiles(attrs, stagedFiles))
	}

	if len(sessionIDs) == 0 {
		return nil
	}

	log.Debug().Strs("session_ids", sessionIDs).Msg("appending trace sessions trailer")

	return appendTrailer(msgFilePath, sessionIDs)
}

// isAmendOfHead reports whether the commit being made replaces HEAD. Git gives
// the commit-msg hook no direct sign of an amend done with -m, but it exports
// the author date of the new commit in GIT_AUTHOR_DATE as "@<unix> <tz>". An
// amend keeps the author date of HEAD, and any other commit, --allow-empty
// included, carries the current time.
//
// An amend with --reset-author, or an author date that the user set in
// another format, is not seen here. The post-rewrite hook still carries the
// sessions over to the local record for those.
func isAmendOfHead(client tracegit.Client, repoRoot string) bool {
	raw, ok := strings.CutPrefix(os.Getenv("GIT_AUTHOR_DATE"), "@")
	if !ok {
		return false
	}

	secs, _, _ := strings.Cut(raw, " ")
	authored, err := strconv.ParseInt(secs, 10, 64)
	if err != nil {
		return false
	}

	headAuthored, err := client.HeadAuthorTime(repoRoot)
	if err != nil {
		return false
	}

	return headAuthored.Unix() == authored
}

// fileOwner is the session currently credited with a staged file's pending
// attribution, and when it made the edit.
type fileOwner struct {
	sessionID string
	editedAt  time.Time
}

// supersededBy reports whether an edit made at editedAt by sessionID takes the
// file over from this owner. Equal timestamps fall to the lower session ID, so
// the trailer stays stable instead of following map iteration order.
func (o fileOwner) supersededBy(sessionID string, editedAt time.Time) bool {
	if editedAt.Equal(o.editedAt) {
		return sessionID < o.sessionID
	}

	return editedAt.After(o.editedAt)
}

// matchSessionsToFiles returns the session IDs that own uncommitted AI line
// attribution for any of the given files. The returned slice is sorted.
//
// Matching is deliberately against Pending rather than Files: a session's full
// range history outlives its commits, so intersecting it would credit a
// long-finished session on every later commit that touches a file it once
// edited, and that commit's whole diff would then be attributed to it.
//
// Each file is owned by the session that edited it last. When two sessions both
// have it pending, the earlier edit no longer describes the file — the later
// session rewrote those lines — so crediting both would attach a session that
// has moved on to this commit and to the pull request carrying it.
func matchSessionsToFiles(attrs []*state.AILineAttribution, files []string) []string {
	fileSet := make(map[string]struct{}, len(files))
	for _, f := range files {
		fileSet[f] = struct{}{}
	}

	owners := make(map[string]fileOwner, len(fileSet))
	for _, attr := range attrs {
		for filePath, edit := range attr.Pending {
			if _, staged := fileSet[filePath]; !staged {
				continue
			}
			if cur, claimed := owners[filePath]; claimed && !cur.supersededBy(attr.SessionID, edit.At) {
				continue
			}

			owners[filePath] = fileOwner{sessionID: attr.SessionID, editedAt: edit.At}
		}
	}

	seen := make(map[string]struct{}, len(owners))
	var sessionIDs []string
	for _, o := range owners {
		if _, dup := seen[o.sessionID]; dup {
			continue
		}
		seen[o.sessionID] = struct{}{}
		sessionIDs = append(sessionIDs, o.sessionID)
	}

	sort.Strings(sessionIDs)

	return sessionIDs
}

// appendTrailer reads the commit message file, appends a Chainloop-Trace-Sessions
// trailer with the given session IDs, and writes the file back.
// Skips if the trailer already exists (idempotent for --amend).
func appendTrailer(msgFilePath string, sessionIDs []string) error {
	content, err := os.ReadFile(msgFilePath)
	if err != nil {
		return fmt.Errorf("read commit message: %w", err)
	}

	msg := string(content)

	if strings.Contains(msg, state.TrailerKey+":") {
		return nil
	}

	trailer := fmt.Sprintf("%s: %s\n", state.TrailerKey, strings.Join(sessionIDs, ", "))

	// Git trailer convention: trailers follow a blank line after the body.
	// Ensure we have at least one blank line before the trailer.
	trimmed := strings.TrimRight(msg, "\n")
	result := trimmed + "\n\n" + trailer

	return os.WriteFile(msgFilePath, []byte(result), 0600)
}

// HandlePostCommitHook handles the post-commit git hook.
// Errors are logged but never returned (to avoid blocking commits).
func HandlePostCommitHook(ctx context.Context, log zerolog.Logger) error {
	if err := handlePostCommit(ctx, log); err != nil {
		log.Debug().Err(err).Msg("post-commit hook failed")
	}

	return nil
}

func handlePostCommit(_ context.Context, log zerolog.Logger) error {
	gitDir, repoRoot, err := tracegit.FindGitDirAndRoot()
	if err != nil {
		return err
	}

	log.Debug().Str("git_dir", gitDir).Msg("post-commit hook invoked")

	client := tracegit.NewGitClient()
	sha, message, err := client.CommitHeadInfo(repoRoot)
	if err != nil {
		return fmt.Errorf("get commit info: %w", err)
	}
	store := state.NewRepoStore(gitDir, repoRoot)
	if err := advanceActiveShellHead(store, repoRoot, sha); err != nil {
		log.Debug().Err(err).Msg("post-commit: advance active shell HEAD failed")
	}

	// Skip merge commits: their content is already attributed in the
	// merged-in branch's commits, so recording them would double-count.
	isMerge, err := client.IsMergeCommit(repoRoot, sha)
	if err != nil {
		return fmt.Errorf("check merge commit: %w", err)
	}
	if isMerge {
		log.Debug().Str("sha", sha).Msg("merge commit, skipping record")

		return nil
	}

	// Prefer the trailer's session IDs when present — they survive rebase
	// and cherry-pick verbatim. Fall back to file-based derivation otherwise.
	sessionIDs := state.ParseSessionIDsFromTrailer(message)
	if len(sessionIDs) == 0 {
		sessionIDs = deriveSessionIDsForCommit(client, store, repoRoot, sha)
	}

	log.Debug().Str("sha", sha).Strs("session_ids", sessionIDs).Msg("recording commit")

	rec := &state.CommitRecord{
		SHA:        sha,
		Message:    message,
		SessionIDs: sessionIDs,
		Timestamp:  state.NowTimestamp(),
	}

	if err := store.SaveCommitRecord(rec); err != nil {
		return fmt.Errorf("save commit record: %w", err)
	}

	// The credited sessions' pending lines have now landed, so retire them.
	// Skipping this is what makes a session accumulate foreign commits: its
	// files stay pending and keep matching every later commit that touches
	// them. Post-commit errors only ever get logged — the commit already
	// exists — so returning here costs nothing but surfaces the failure.
	if len(sessionIDs) > 0 {
		if err := settleCommittedLines(client, store, repoRoot, sha, sessionIDs); err != nil {
			return err
		}
	}

	log.Info().Str("sha", sha).Msg("commit record saved")

	return nil
}

// settleBatchMemoryBudget bounds the aggregate byte size of worktree and
// committed file contents held in memory for a single batch during
// settleCommittedLines. Normal commits fit in one FilesAt batch, while larger
// commits are split into multiple byte-bounded batches and individual files
// exceeding the budget are settled via streaming comparison.
const settleBatchMemoryBudget int64 = 8 * 1024 * 1024

// settleCommittedLines closes, for each session of a commit, the open lines
// that the commit took and the ones that are gone from the worktree. The
// session's other open lines stay pending for a later commit (R-006).
func settleCommittedLines(client tracegit.Client, store *state.Store, repoRoot, sha string, sessionIDs []string) error {
	return settleCommittedLinesWithBudget(client, store, repoRoot, sha, sessionIDs, settleBatchMemoryBudget)
}

func settleCommittedLinesWithBudget(client tracegit.Client, store *state.Store, repoRoot, sha string, sessionIDs []string, maxBatchBytes int64) error {
	committed := commitFiles(client, repoRoot, sha)
	if len(committed) == 0 {
		return nil
	}

	// A commit that cannot be read settles no line. Its files still get a
	// marker, so that legacy files retire as before.
	linesByPath := make(map[string]tracegit.FileLines)
	if lines, err := client.CommitLines(repoRoot, sha); err == nil {
		for _, fl := range lines {
			linesByPath[fl.Path] = fl
		}
	}
	attrs := make(map[string]*state.AILineAttribution, len(sessionIDs))
	pendingPaths := make(map[string]struct{})
	settledBySession := make(map[string]map[string]state.LineSet, len(sessionIDs))

	for _, sid := range sessionIDs {
		attr := store.LoadAILineAttribution(sid)
		attrs[sid] = attr
		settledBySession[sid] = make(map[string]state.LineSet)

		for _, path := range committed {
			if _, pending := attr.Pending[path]; pending {
				pendingPaths[path] = struct{}{}
			}
		}
	}

	paths := make([]string, 0, len(pendingPaths))
	for _, path := range committed {
		if _, pending := pendingPaths[path]; pending {
			paths = append(paths, path)
		}
	}

	if len(paths) > 0 {
		commitReader, prepareErr := client.PrepareCommitFiles(repoRoot, sha, paths)
		if prepareErr != nil {
			// Commit resolution/reading failed: do not treat files as absent,
			// and settle each path with clean=false using streaming worktree reads.
			for _, path := range paths {
				settleOversizedPath(nil, repoRoot, sessionIDs, attrs, linesByPath[path], path, settledBySession)
			}
		} else {
			defer func() { _ = commitReader.Close() }()

			batches, oversizedPaths := partitionPendingPaths(repoRoot, paths, commitReader, maxBatchBytes)
			for _, batch := range batches {
				if err := settleBatch(commitReader, repoRoot, sessionIDs, attrs, linesByPath, batch, maxBatchBytes, settledBySession); err != nil {
					return err
				}
			}
			for _, path := range oversizedPaths {
				settleOversizedPath(commitReader, repoRoot, sessionIDs, attrs, linesByPath[path], path, settledBySession)
			}
		}
	}

	for _, sid := range sessionIDs {
		if err := store.MarkCommitted(sid, sha, settledBySession[sid]); err != nil {
			return fmt.Errorf("mark attribution committed for session %s: %w", sid, err)
		}
	}

	return nil
}

func partitionPendingPaths(repoRoot string, paths []string, commitReader tracegit.CommitFileReader, maxBatchBytes int64) (batches [][]string, oversized []string) {
	var currentBatch []string
	var currentBatchBytes int64

	for _, path := range paths {
		if maxBatchBytes <= 0 {
			oversized = append(oversized, path)
			continue
		}

		commitSize, _ := commitReader.Size(path)
		var wtSize int64
		if info, err := os.Stat(filepath.Join(repoRoot, path)); err == nil {
			wtSize = info.Size()
		}

		estBytes := wtSize + commitSize
		if wtSize > maxBatchBytes || commitSize > maxBatchBytes || estBytes > maxBatchBytes {
			oversized = append(oversized, path)
			continue
		}

		if len(currentBatch) > 0 && currentBatchBytes+estBytes > maxBatchBytes {
			batches = append(batches, currentBatch)
			currentBatch = nil
			currentBatchBytes = 0
		}

		currentBatch = append(currentBatch, path)
		currentBatchBytes += estBytes
	}

	if len(currentBatch) > 0 {
		batches = append(batches, currentBatch)
	}

	return batches, oversized
}

type worktreeReadResult struct {
	content   []byte
	missing   bool
	oversized bool
	err       error
}

func readBoundedWorktreeFile(fullPath string, maxBytes int64) worktreeReadResult {
	f, err := os.Open(fullPath)
	if err != nil {
		return worktreeReadResult{
			missing: errors.Is(err, os.ErrNotExist),
			err:     err,
		}
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return worktreeReadResult{err: err}
	}
	if int64(len(data)) > maxBytes {
		return worktreeReadResult{oversized: true}
	}

	return worktreeReadResult{content: data}
}

func settleBatch(
	commitReader tracegit.CommitFileReader,
	repoRoot string,
	sessionIDs []string,
	attrs map[string]*state.AILineAttribution,
	linesByPath map[string]tracegit.FileLines,
	batch []string,
	maxBatchBytes int64,
	settledBySession map[string]map[string]state.LineSet,
) error {
	worktreeByPath := make(map[string]worktreeReadResult, len(batch))
	var batchBytes int64
	var toFetch []string
	var deferredOversized []string

	for _, path := range batch {
		commitSize, _ := commitReader.Size(path)
		remaining := maxBatchBytes - batchBytes - commitSize
		if remaining < 0 {
			deferredOversized = append(deferredOversized, path)
			continue
		}

		wt := readBoundedWorktreeFile(filepath.Join(repoRoot, path), remaining)
		if wt.oversized {
			deferredOversized = append(deferredOversized, path)
			continue
		}
		batchBytes += int64(len(wt.content)) + commitSize
		worktreeByPath[path] = wt
		toFetch = append(toFetch, path)
	}

	if len(toFetch) > 0 {
		atCommitByPath, readErr := commitReader.ReadBatch(toFetch)
		if readErr != nil {
			atCommitByPath = make(map[string][]byte, len(toFetch))
			for _, path := range toFetch {
				content, err := commitReader.ReadFile(path)
				if err == nil {
					atCommitByPath[path] = content
				}
			}
		}

		for _, path := range toFetch {
			atCommit, readable := atCommitByPath[path]
			wt := worktreeByPath[path]
			clean := readable && (wt.err == nil || wt.missing) && bytes.Equal(wt.content, atCommit)

			for _, sid := range sessionIDs {
				attr := attrs[sid]
				if _, pending := attr.Pending[path]; !pending {
					continue
				}

				settledBySession[sid][path] = attribution.SettleCommit(
					attr.Open[path],
					linesByPath[path],
					wt.content,
					clean,
				)
			}
		}
	}
	worktreeByPath = nil

	for _, path := range deferredOversized {
		settleOversizedPath(commitReader, repoRoot, sessionIDs, attrs, linesByPath[path], path, settledBySession)
	}

	return nil
}

func settleOversizedPath(
	commitReader tracegit.CommitFileReader,
	repoRoot string,
	sessionIDs []string,
	attrs map[string]*state.AILineAttribution,
	committedLines tracegit.FileLines,
	path string,
	settledBySession map[string]map[string]state.LineSet,
) {
	clean, wtFile, wtErr := compareWorktreeAndCommitStreaming(commitReader, repoRoot, path)
	if wtFile != nil {
		defer wtFile.Close()
	}

	var present state.LineCounts
	if !clean && wtErr == nil && wtFile != nil {
		if candidates := pendingAddedCandidates(sessionIDs, attrs, path); len(candidates) > 0 {
			if _, err := wtFile.Seek(0, io.SeekStart); err == nil {
				if counts, err := attribution.FingerprintMatchingReader(wtFile, candidates); err == nil {
					present = counts
				}
			}
		}
	}

	for _, sid := range sessionIDs {
		attr := attrs[sid]
		if _, pending := attr.Pending[path]; !pending {
			continue
		}

		settledBySession[sid][path] = attribution.SettleCommitWithWorktreeCounts(
			attr.Open[path],
			committedLines,
			present,
			clean,
		)
	}
}

func pendingAddedCandidates(sessionIDs []string, attrs map[string]*state.AILineAttribution, path string) state.LineCounts {
	var candidates state.LineCounts
	for _, sid := range sessionIDs {
		attr := attrs[sid]
		if _, pending := attr.Pending[path]; !pending {
			continue
		}
		open := attr.Open[path]
		if open == nil || len(open.Added) == 0 {
			continue
		}
		if candidates == nil {
			candidates = make(state.LineCounts, len(open.Added))
		}
		for fp, count := range open.Added {
			if count > candidates[fp] {
				candidates[fp] = count
			}
		}
	}

	return candidates
}

func compareWorktreeAndCommitStreaming(commitReader tracegit.CommitFileReader, repoRoot, path string) (clean bool, wtFile *os.File, wtErr error) {
	wtFile, wtErr = os.Open(filepath.Join(repoRoot, path))
	if commitReader == nil {
		return false, wtFile, wtErr
	}

	blobReader, commitErr := commitReader.OpenFile(path)
	if commitErr != nil {
		if blobReader != nil {
			_ = blobReader.Close()
		}
		return false, wtFile, wtErr
	}
	if wtErr != nil {
		if blobReader != nil {
			_ = blobReader.Close()
		}
		return errors.Is(wtErr, os.ErrNotExist) && blobReader == nil, wtFile, wtErr
	}
	if blobReader == nil {
		return readersEqual(wtFile, bytes.NewReader(nil)), wtFile, nil
	}

	equal := readersEqual(wtFile, blobReader)
	if closeErr := blobReader.Close(); closeErr != nil {
		return false, wtFile, nil
	}

	return equal, wtFile, nil
}

func readersEqual(a, b io.Reader) bool {
	const chunkSize = 32 * 1024
	bufA := make([]byte, chunkSize)
	bufB := make([]byte, chunkSize)

	for {
		nA, errA := io.ReadFull(a, bufA)
		nB, errB := io.ReadFull(b, bufB)
		if nA != nB || !bytes.Equal(bufA[:nA], bufB[:nB]) {
			return false
		}
		eofA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		eofB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		if (errA != nil && !eofA) || (errB != nil && !eofB) || eofA != eofB {
			return false
		}
		if eofA {
			return true
		}
	}
}

// HandlePostRewriteHook handles the post-rewrite git hook, which git runs after
// `commit --amend` and `rebase` with one "<old-sha> <new-sha> [extra]" line per
// rewritten commit on stdin.
// Errors are logged but never returned (to avoid blocking the rewrite).
func HandlePostRewriteHook(_ context.Context, log zerolog.Logger) error {
	if err := handlePostRewrite(os.Stdin, log); err != nil {
		log.Debug().Err(err).Msg("post-rewrite hook failed")
	}

	return nil
}

// handlePostRewrite copies the session IDs of each rewritten commit onto the
// record of the commit that replaced it. Without this, an amend that replaces
// the message loses the trailer, and post-commit cannot derive the sessions
// again because the original commit already consumed their pending ranges. The
// old record is then dropped as an orphan at push time, taking the sessions
// with it.
//
// Only records that post-commit already wrote are updated: the rewrite hook
// carries sessions forward, it does not decide which commits are recorded.
func handlePostRewrite(r io.Reader, log zerolog.Logger) error {
	gitDir, repoRoot, err := tracegit.FindGitDirAndRoot()
	if err != nil {
		return err
	}

	log.Debug().Str("git_dir", gitDir).Msg("post-rewrite hook invoked")

	store := state.NewRepoStore(gitDir, repoRoot)
	records, err := store.LoadAllCommitRecords()
	if err != nil {
		return fmt.Errorf("load commit records: %w", err)
	}

	bySHA := make(map[string]*state.CommitRecord, len(records))
	for _, rec := range records {
		bySHA[rec.SHA] = rec
	}

	// A squash maps several old commits onto one new commit, so collect the
	// sessions of all of them before writing.
	inherited := make(map[string][]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}

		if old, ok := bySHA[fields[0]]; ok && len(old.SessionIDs) > 0 {
			inherited[fields[1]] = append(inherited[fields[1]], old.SessionIDs...)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read rewritten commits: %w", err)
	}

	for newSHA, sessionIDs := range inherited {
		rec, ok := bySHA[newSHA]
		if !ok {
			log.Debug().Str("sha", newSHA).Msg("no record for rewritten commit, skipping")
			continue
		}

		merged := mergeSessionIDs(rec.SessionIDs, sessionIDs)
		if len(merged) == len(rec.SessionIDs) {
			continue
		}

		log.Debug().Str("sha", newSHA).Strs("session_ids", merged).Msg("carrying sessions over to rewritten commit")

		rec.SessionIDs = merged
		if err := store.SaveCommitRecord(rec); err != nil {
			return fmt.Errorf("save commit record %s: %w", newSHA, err)
		}
	}

	return nil
}

// mergeSessionIDs returns the sorted union of a and b without duplicates.
func mergeSessionIDs(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, id := range list {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}

	sort.Strings(out)

	return out
}

// deriveSessionIDsForCommit scans ai-lines data and returns session IDs
// that have uncommitted attribution for any file in the given commit.
func deriveSessionIDsForCommit(client tracegit.Client, store *state.Store, repoRoot, headSHA string) []string {
	attrs, err := store.LoadAllAILineAttributions()
	if err != nil || len(attrs) == 0 {
		return nil
	}

	files := commitFiles(client, repoRoot, headSHA)
	if len(files) == 0 {
		return nil
	}

	return matchSessionsToFiles(attrs, files)
}

// commitFiles returns the paths the commit at sha changed relative to its
// parent. Returns nil when the diff cannot be read, which leaves callers
// treating the commit as touching nothing rather than failing the hook.
func commitFiles(client tracegit.Client, repoRoot, sha string) []string {
	changes, err := client.CodeChangesForRange(repoRoot, sha, sha)
	if err != nil || len(changes.Files) == 0 {
		return nil
	}

	files := make([]string, 0, len(changes.Files))
	for _, f := range changes.Files {
		files = append(files, f.Path)
	}

	return files
}

// filterCurrentBranchCommits returns the subset of records whose SHA is
// reachable from HEAD but not from the default remote branch (i.e. on-branch),
// and which are not merge commits. Records pointing at SHAs that no longer
// exist in the branch — typically left behind by a rebase — are dropped.
//
// If the branch SHA list cannot be obtained, returns the input unchanged
// (best-effort: missing context shouldn't block attestation).
func filterCurrentBranchCommits(client tracegit.Client, repoRoot string, records []*state.CommitRecord, log zerolog.Logger) []*state.CommitRecord {
	branchSHAs, err := client.BranchCommitSHAs(repoRoot)
	if err != nil {
		log.Debug().Err(err).Msg("could not enumerate branch commits, skipping orphan filter")

		return records
	}

	inBranch := make(map[string]struct{}, len(branchSHAs))
	for _, sha := range branchSHAs {
		inBranch[sha] = struct{}{}
	}

	filtered := make([]*state.CommitRecord, 0, len(records))
	for _, rec := range records {
		if _, ok := inBranch[rec.SHA]; !ok {
			log.Debug().Str("sha", rec.SHA).Msg("dropping orphan commit record (not in branch)")
			continue
		}

		isMerge, err := client.IsMergeCommit(repoRoot, rec.SHA)
		if err != nil {
			log.Debug().Err(err).Str("sha", rec.SHA).Msg("could not check merge status, dropping defensively")
			continue
		}
		if isMerge {
			log.Debug().Str("sha", rec.SHA).Msg("dropping merge commit record")
			continue
		}

		filtered = append(filtered, rec)
	}

	return filtered
}

// recordRebasedCommits creates a commit record for each commit of the current
// branch that carries a Chainloop-Trace-Sessions trailer but has no record. A
// rebase that ran outside this clone (for example the GitHub "Update branch"
// button, or a rebase in another clone) gives the commits new SHAs without
// running post-commit, so no record exists for them. Without this step the
// orphan filter drops the old records and the push sends none of the rebased
// commits.
//
// Only sessions with a local session record are taken from the trailer: the
// trailer is text that the commit author controls. Merge commits are skipped,
// as post-commit does. An existing record is never changed. It returns records
// with the new records appended. When the branch commits cannot be listed, it
// returns records unchanged.
func recordRebasedCommits(client tracegit.Client, store *state.Store, repoRoot string, records []*state.CommitRecord, sessionRecords map[string]*state.SessionRecord, log zerolog.Logger) []*state.CommitRecord {
	if len(sessionRecords) == 0 {
		return records
	}

	// One read of the commits that carry a trailer: an unrecorded commit
	// without one is never recorded, and the branch can hold the whole
	// history when no base branch is found.
	candidates, err := client.BranchCommits(repoRoot, state.TrailerKey+":")
	if err != nil {
		log.Debug().Err(err).Msg("could not enumerate branch commits, skipping rebased commit recovery")

		return records
	}

	recorded := make(map[string]struct{}, len(records))
	for _, rec := range records {
		recorded[rec.SHA] = struct{}{}
	}

	// Walk the branch oldest first. A rebase replays its commits in the same
	// second, so each new record gets a timestamp after the previous one: the
	// timestamp is what orders the commits of a session.
	var prev time.Time
	for _, commit := range slices.Backward(candidates) {
		sha := commit.SHA
		if _, ok := recorded[sha]; ok || commit.Parents > 1 {
			continue
		}

		var sessionIDs []string
		for _, sid := range state.ParseSessionIDsFromTrailer(commit.Message) {
			if _, known := sessionRecords[sid]; known {
				sessionIDs = append(sessionIDs, sid)
			}
		}
		if len(sessionIDs) == 0 {
			continue
		}

		// The committer date keeps the commits before a commit made after
		// the pull, which the time of this push would not.
		ts := commit.CommittedAt.UTC().Truncate(time.Second)
		if !ts.After(prev) {
			ts = prev.Add(time.Second)
		}
		prev = ts

		rec := &state.CommitRecord{
			SHA:        sha,
			Message:    commit.Message,
			SessionIDs: sessionIDs,
			Timestamp:  ts.Format(time.RFC3339),
		}
		if err := store.SaveCommitRecord(rec); err != nil {
			log.Debug().Err(err).Str("sha", sha).Msg("could not save rebased commit record")
			continue
		}

		log.Debug().Str("sha", sha).Strs("session_ids", sessionIDs).Msg("recorded rebased commit from its trailer")
		records = append(records, rec)
	}

	return records
}

// RunTracePushOpts configures RunTracePush behaviour.
type RunTracePushOpts struct {
	// AllowEmpty makes the push attest every recorded session even when
	// no AI-attributed commits exist. Used by `chainloop trace run`,
	// which drives one-shot agent sessions that may produce no commits.
	AllowEmpty bool

	// ProjectName, when set, overrides the projectName read from
	// .chainloop.yml. Lets `trace run` operate without mutating the repo
	// config.
	ProjectName string
	// Organization, when set, overrides the organization read from
	// .chainloop.yml.
	Organization string
	// WorkflowName, when set, overrides the workflowName read from
	// .chainloop.yml.
	WorkflowName string
	// ProjectVersion, when set, targets a specific project version for
	// the attestation. Empty means use the latest version.
	ProjectVersion string
	// IgnoreYAML disables the .chainloop.yml fallback used to fill in
	// identity fields. `trace run` sets this so its attestations depend
	// only on CLI flags. Pre-push hook callers leave it false to keep
	// reading the repo config.
	IgnoreYAML bool
	// SkipAgentNotification suppresses recording session links for an agent
	// hook to show later. `trace run` sets it: it reaches the push only
	// after the agent it wrapped has exited, so no hook of that agent can
	// fire again, and its own terminal already showed the links.
	SkipAgentNotification bool

	// Mode records how the session was driven, as one of the
	// aicodingsession.Mode* constants: ModeCoding for the git-hook path
	// installed by `trace init`, ModeGeneric for `trace run`. Both entry
	// points reach this same push, so the mode has to come from the caller —
	// nothing in the session itself distinguishes them. Empty means
	// ModeCoding.
	Mode string

	// ActionOpts is the root command's initialized options, used to build
	// the attestation executor. Required: the push cannot run without it.
	ActionOpts *ActionsOpts
	// CLIVersion is the bare CLI version recorded in the attestation
	// predicate.
	CLIVersion string
}

// HandlePrePushHook handles the pre-push git hook. The caller passes a
// returned error through PrePushFailure.
func HandlePrePushHook(ctx context.Context, log zerolog.Logger, opts RunTracePushOpts) error {
	drainPushStdin()

	return RunTracePush(ctx, log, opts)
}

// HandlePrePushHookLocal stores the recorded session evidence to disk instead of
// pushing an attestation, for a repository configured with traceStorage: LOCAL
// (R-009). It makes no control-plane call. Like the control-plane path it drains
// the push stdin first, to avoid a SIGPIPE on the git side, then runs the same
// assembly and writes the evidence under the configured tracePath. It tells the
// user where the session went (R-012).
//
// "Nothing recorded" is not an error, so a human-only push is never blocked;
// only a genuine store failure is returned, which the caller turns into a
// blocked push when traceRequired is set.
func HandlePrePushHookLocal(ctx context.Context, log zerolog.Logger, cliVersion string) error {
	drainPushStdin()

	stored, tracePath, err := RunTraceLocalStore(ctx, log, RunTraceLocalStoreOpts{
		NoRedact:   traceNoRedactFromEnv(),
		Mode:       aicodingsession.ModeCoding,
		CLIVersion: cliVersion,
	})
	if err != nil {
		return fmt.Errorf("store session evidence locally: %w", err)
	}

	if stored == 0 {
		log.Info().Msg("no new AI coding session evidence to store")

		return nil
	}

	log.Info().Int("sessions", stored).Msgf("AI coding session evidence stored at %s", tracePath)

	return nil
}

// PrePushFailure decides what a failed pre-push hook does. The managed
// pre-push script propagates the hook's exit status to git. When
// requireTrace is true, it returns the error so that the git push is
// blocked. When false, it logs a warning, so the user knows why the session
// is missing, and returns nil so the push continues.
func PrePushFailure(err error, requireTrace bool, log zerolog.Logger) error {
	if requireTrace {
		return fmt.Errorf("attestation failed (--require-trace is enabled): %w", err)
	}

	if msg, ok := AuthErrorMessage(err); ok {
		log.Warn().Msgf("AI coding session not uploaded: %s", msg)
	} else {
		log.Warn().Err(err).Msg("AI coding session not uploaded")
	}

	return nil
}

// RunTracePush gathers AI-coding-session evidence from the local trace
// state and emits a Chainloop attestation. Shared between the pre-push
// git hook and `chainloop trace run`.
//
//nolint:gocyclo // straight-line orchestration of the pre-push flow; splitting it would only move the branches
func RunTracePush(ctx context.Context, log zerolog.Logger, opts RunTracePushOpts) error {
	store, repoRoot, err := state.Locate()
	if err != nil {
		return err
	}

	sessionMode := aicodingsession.ResolveMode(opts.Mode)

	log.Debug().Str("state_dir", store.Dir()).Str("repo_root", repoRoot).
		Bool("allow_empty", opts.AllowEmpty).Str("mode", sessionMode).Msg("trace push invoked")

	sessions, aiCommits, err := gatherPushSessions(ctx, store, repoRoot, sessionMode, opts.AllowEmpty, log)
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		log.Info().Msg("no new AI coding session evidence to attest")

		return nil
	}

	// Create attestation using local state file to avoid conflicts with other attestations
	localStatePath := store.AttestationStatePath()
	defer func() { _ = os.Remove(localStatePath) }()

	projectName, organization, workflowName := resolvePushIdentity(repoRoot, opts)
	if projectName == "" {
		if opts.IgnoreYAML {
			return fmt.Errorf("no project name provided")
		}

		return fmt.Errorf("no project name found (pass via options or .chainloop.yml)")
	}

	log.Debug().Str("project", projectName).Msg("resolved project for trace push")

	execOpts := []ExecutorOption{WithLocalStatePath(localStatePath), WithLogger(log)}
	if organization != "" {
		log.Debug().Str("forced_org", organization).Msg("forcing organization for trace push")
		execOpts = append(execOpts, WithForcedOrganization(organization))
	}
	executor, err := NewAttestationExecutor(opts.ActionOpts, opts.CLIVersion, execOpts...)
	if err != nil {
		// Warn (not debug): a misconfiguration here means no attestation is
		// sent at all, and the pre-push hook swallows the returned error
		// unless require-trace is on.
		log.Warn().Err(err).Msg("skipping trace attestation")

		return err
	}
	defer func() { _ = executor.Close() }()

	attestationID, err := executor.Init(ctx, workflowName, projectName, opts.ProjectVersion)
	if err != nil {
		return fmt.Errorf("attestation init: %w", err)
	}

	log.Debug().Str("attestation_id", attestationID).Msg("attestation initialized")

	// Add evidence for each session: its spec materials first, so that the
	// session material can record their digests, then the session itself.
	attestedSessions, attestedSpecs := attachSessionEvidence(ctx, executor, store, sessions, log, false)

	if len(attestedSessions) == 0 {
		log.Debug().Msg("no evidence successfully added, resetting attestation")
		_ = executor.Reset(ctx, AttestationResetTriggerCancelled, "no CHAINLOOP_AI_CODING_SESSION evidence added")

		return nil
	}

	// Push attestation
	log.Debug().Msg("pushing attestation")
	res, err := executor.Push(ctx)
	if err != nil {
		return fmt.Errorf("attestation push: %w", err)
	}

	// Tell the user where each session landed. The organization comes from the
	// control plane rather than opts.Organization, which is empty whenever the
	// CLI's current org is used.
	links := logAttestedSessions(log, res.UIDashboardURL, res.GetOrganization(), attestedSessions)

	// Hand the links to the agent hook that runs after this push. When the
	// push was driven by a coding agent's shell tool, the log line above is
	// captured into that tool's output rather than shown to the user, so the
	// hook is what actually puts the link in front of them. A failure here
	// costs a notification, never the attestation that already succeeded.
	//
	// The caller tells us whether to skip, rather than us inferring it from
	// on-disk state: the trace-run sentinel outlives a killed run, and
	// reading it here would silently suppress every later notification in
	// that repository.
	if opts.SkipAgentNotification {
		log.Debug().Msg("caller already showed the links; not recording them for an agent hook")
	} else if err := store.SavePendingLinks(links); err != nil {
		log.Debug().Err(err).Msg("could not record session links for the agent hook")
	}

	log.Debug().Msg("attestation pushed, wiping single-use trace state")

	// A later push of each session keeps the spec files recorded here, so
	// that the limit never drops a spec that is already in the evidence.
	for sessionID, fileNames := range attestedSpecs {
		recordPushedSpecs(store, sessionID, fileNames, log)
	}

	finalizePush(store, repoRoot, aiCommits, log)

	return nil
}

// sessionCommitGroups groups the AI commits by the sessions that contributed to
// them, each group sorted oldest first. With allowEmpty and no AI commits it
// falls back to the active sessions, so their evidence is assembled even when
// they produced no commit on this branch (the trace-run and local-store paths).
// A session that has ended without a commit is left out: assembling it on every
// later push would republish the same stale evidence.
//
// A commit that joined a session (spec issue-3639 R-010) is in the group of
// that session too. A session with joined commits only is left out: its own
// commits are not on this branch, so the push cannot rebuild it (D-013).
func sessionCommitGroups(aiCommits []*state.CommitRecord, sessionRecords map[string]*state.SessionRecord, allowEmpty bool) map[string][]*state.CommitRecord {
	groups := make(map[string][]*state.CommitRecord)
	own := make(map[string]bool)
	for _, c := range aiCommits {
		for _, sid := range c.AllSessionIDs() {
			groups[sid] = append(groups[sid], c)
		}
		for _, sid := range c.SessionIDs {
			own[sid] = true
		}
	}
	for sid, commits := range groups {
		if !own[sid] {
			delete(groups, sid)
			continue
		}
		sort.SliceStable(commits, func(i, j int) bool {
			return commits[i].Timestamp < commits[j].Timestamp
		})
	}

	if len(aiCommits) == 0 && allowEmpty {
		for sid, rec := range sessionRecords {
			if rec == nil || !rec.Active {
				continue
			}
			groups[sid] = nil
		}
	}

	return groups
}

// gatherPushSessions runs the shared front half of a push: it loads the commit
// records, drops those not on the current branch, applies the idempotency
// short-circuits, groups the AI commits by session, and assembles each
// session's evidence. It returns the assembled sessions and the AI commits that
// back them, which finalizePush later marks tracked. An empty session slice
// means there is nothing new to record (no AI commits, or every one already
// tracked); the caller decides what to tell the user. allowEmpty mirrors
// RunTracePushOpts.AllowEmpty. The assembly (buildSessionEvidence) is shared by
// the control-plane push and the local store, so the two cannot drift (D-001).
func gatherPushSessions(ctx context.Context, store *state.Store, repoRoot, sessionMode string, allowEmpty bool, log zerolog.Logger) ([]sessionEvidence, []*state.CommitRecord, error) {
	allCommits, err := store.LoadAllCommitRecords()
	if err != nil {
		return nil, nil, fmt.Errorf("load commit records: %w", err)
	}
	log.Debug().Int("commit_count", len(allCommits)).Msg("loaded commit records")

	gitClient := tracegit.NewGitClient()

	sessionRecords, err := store.LoadAllSessionRecords()
	if err != nil {
		log.Debug().Err(err).Msg("could not load session records")
	}

	// A rebase that ran without the hooks (for example the GitHub "Update
	// branch" button) left branch commits with a trailer but no record.
	// Record them again before the orphan filter drops their old records.
	allCommits = recordRebasedCommits(gitClient, store, repoRoot, allCommits, sessionRecords, log)

	// Drop orphan records (SHAs no longer in the branch — typically left over
	// by a rebase) and any record that turns out to belong to a merge commit.
	allCommits = filterCurrentBranchCommits(gitClient, repoRoot, allCommits, log)

	// A new commit can replace lines of a session that a previous push sent.
	// That session is sent again, with its new net numbers (spec issue-3639
	// R-004), and a commit in no session joins it (R-010).
	ledgers := loadLedgers(store, log)
	affected, failed := scanReplacements(gitClient, store, repoRoot, allCommits, ledgers, log)
	// A commit in no session that could not be read stays untracked, so the
	// next push reads it again. It is never sent itself, so the retry does not
	// send a session twice. A commit of a session is sent with its session, and
	// is tracked like any other: a replacement in it that the scan missed is
	// not found later.
	retry := func(c *state.CommitRecord) bool { return failed[c.SHA] && len(c.SessionIDs) == 0 }
	scanned := slices.DeleteFunc(slices.Clone(allCommits), retry)

	// Discard commits that neither belong to nor joined a session (no AI
	// agent involved).
	var aiCommits []*state.CommitRecord
	var untrackedAICommits int
	for _, c := range allCommits {
		if len(c.AllSessionIDs()) > 0 {
			aiCommits = append(aiCommits, c)
			if !c.Tracked && !retry(c) {
				untrackedAICommits++
			}
		}
	}

	if len(aiCommits) == 0 && !allowEmpty {
		log.Debug().Msg("no AI-assisted commits")
		markScanned(store, scanned, log)

		return nil, nil, nil
	}

	// If every candidate AI commit has already been recorded by a previous
	// successful run, and no new commit replaced lines of a session, there is
	// nothing new. Short-circuit so a no-op `git push` does not re-record the
	// same evidence.
	if len(aiCommits) > 0 && untrackedAICommits == 0 && len(affected) == 0 && !allowEmpty {
		log.Debug().Int("ai_commit_count", len(aiCommits)).Msg("all AI-assisted commits already recorded")
		markScanned(store, scanned, log)

		return nil, aiCommits, nil
	}

	sessionCommits := sessionCommitGroups(aiCommits, sessionRecords, allowEmpty)
	if len(sessionCommits) == 0 {
		log.Debug().Msg("no AI coding sessions to record")

		return nil, aiCommits, nil
	}
	log.Debug().Int("session_count", len(sessionCommits)).Msg("grouped commits by session")

	sessions := buildSessionEvidence(ctx, store, repoRoot, gitClient, sessionCommits, sessionRecords, ledgers, sessionMode, log)
	if len(sessions) == 0 {
		log.Debug().Msg("no session evidence could be generated")
	}

	// Every commit of the branch that the scan could read is marked tracked
	// once the evidence is out.
	return sessions, scanned, nil
}

// markScanned marks tracked the commits in no session that scanReplacements
// read, when the push has nothing to send. They replaced no line of a session,
// and reading them again on each push would only repeat the blame.
func markScanned(store *state.Store, records []*state.CommitRecord, log zerolog.Logger) {
	for _, c := range records {
		if c.Tracked || len(c.AllSessionIDs()) > 0 {
			continue
		}
		c.Tracked = true
		if err := store.SaveCommitRecord(c); err != nil {
			log.Debug().Err(err).Str("sha", c.SHA).Msg("could not mark commit record as tracked")
		}
	}
}

// loadLedgers returns the AI line ledger of every session, by session ID.
func loadLedgers(store *state.Store, log zerolog.Logger) map[string]*state.AILineAttribution {
	ledgers := make(map[string]*state.AILineAttribution)
	attrs, err := store.LoadAllAILineAttributions()
	if err != nil {
		log.Debug().Err(err).Msg("could not load AI line attributions")

		return ledgers
	}
	for _, a := range attrs {
		ledgers[a.SessionID] = a
	}

	return ledgers
}

// finalizePush marks the commits that this run read as tracked and prunes the
// single-use trace state, so a later `git push` with no new commits
// short-circuits in gatherPushSessions rather than re-recording. Every step is
// best-effort: the evidence is already out, and at worst the next run repeats
// the work. It is shared by the control-plane push and the local store, so both
// get the same idempotency.
func finalizePush(store *state.Store, repoRoot string, commits []*state.CommitRecord, log zerolog.Logger) {
	for _, c := range commits {
		if c.Tracked {
			continue
		}
		c.Tracked = true
		if err := store.SaveCommitRecord(c); err != nil {
			log.Debug().Err(err).Str("sha", c.SHA).Msg("could not mark commit record as tracked")
		}
	}

	_ = store.WipeTraceDir()

	gitClient := tracegit.NewGitClient()
	if liveSHAs, err := gitClient.LocalReachableSHAs(repoRoot); err == nil {
		if err := store.GCOrphans(liveSHAs); err != nil {
			log.Debug().Err(err).Msg("orphan GC failed; trace state is intact but not pruned")
		}
	} else {
		log.Debug().Err(err).Msg("could not enumerate local branch SHAs; skipping orphan GC")
	}
}

// sessionEvidence is the evidence of one session before it is added to the
// attestation. It is written out only once the attestation exists, because it
// records the digests of the spec and skill materials added to it first.
type sessionEvidence struct {
	sessionID string
	provider  trace.Provider
	evidence  *aicodingsession.Evidence
	specs     []spec.Capture
	skills    []sessionSkill
}

// buildSessionEvidence parses each session of the push into its evidence,
// with the specs and the skills that go into the attestation next to it. A
// session that cannot be read is left out, with a warning in the log.
func buildSessionEvidence(ctx context.Context, store *state.Store, repoRoot string, gitClient tracegit.Client, sessionCommits map[string][]*state.CommitRecord, sessionRecords map[string]*state.SessionRecord, ledgers map[string]*state.AILineAttribution, sessionMode string, log zerolog.Logger) []sessionEvidence {
	// Collect repo-level context once (same for all sessions)
	rawDir := store.RawSessionDir()

	gitCtx, gitCtxErr := gitClient.Context(repoRoot)
	if gitCtxErr != nil {
		log.Debug().Err(gitCtxErr).Msg("could not collect git context")
	}

	isGenerated := gitClient.GeneratedMatcher(repoRoot)

	// The lines of each commit and the blame of each file at the pushed
	// commit, read once for all sessions.
	lineCache := newLineCache(gitClient, repoRoot, log)

	var sessions []sessionEvidence

	for sessionID, commits := range sessionCommits {
		log.Debug().Str("session", sessionID).Int("commits", len(commits)).Msg("processing session")

		provider := providerForSession(sessionRecords, sessionID)
		if provider == nil {
			log.Debug().Str("session", sessionID).Msg("no provider registered for session, skipping")
			continue
		}

		parseOpts := &trace.ParseOpts{
			SessionDir: rawDir,
			SessionID:  sessionID,
		}
		var sessionCwd, transcriptPath string
		if rec, ok := sessionRecords[sessionID]; ok && rec != nil {
			parseOpts.AgentVersion = rec.AgentVersion
			parseOpts.Model = rec.Model
			sessionCwd = rec.Cwd
			transcriptPath = rec.TranscriptPath
		}

		// Fresh copy of session data before parsing — the session-start copy
		// may be stale if more conversation happened between start and push.
		copyErr := provider.CopySessionData(store, sessionLocation(sessionID, sessionCwd, transcriptPath, repoRoot))
		if copyErr != nil {
			log.Debug().Err(copyErr).Str("session", sessionID).Msg("could not refresh session data")
		}

		result, err := provider.ParseSession(ctx, parseOpts)
		if err != nil {
			// Warn, not debug: commits carry this session in their trailer,
			// so a missing attestation fails the checks on the pull request,
			// and this is the only place that says why.
			log.Warn().Err(err).AnErr("copy_error", copyErr).Str("session", sessionID).
				Msg("could not read the transcript of an AI session named in the pushed commits; no evidence is sent for it")
			continue
		}

		// Set by the caller rather than the provider: the mode is about how the
		// session was driven, not about which agent produced it.
		result.Data.Session.Mode = sessionMode

		// The sources the agent captured in the directory the session-start
		// hook handed it. A spec left out of the evidence is recorded as a
		// warning, so that the missing spec is visible to whoever reads the
		// session.
		captures, specWarnings := readSessionSpecs(store, repoRoot, sessionID, log)
		result.Data.Warnings = append(result.Data.Warnings, specWarnings...)

		// The skills that the session used, each with the copy of its folder
		// that a hook made when the session used it.
		skills, skillWarnings := readSessionSkills(provider, store, parseOpts, repoRoot, log)
		result.Data.Warnings = append(result.Data.Warnings, skillWarnings...)

		// Apply repo-wide context with per-session commit overrides
		if gitCtxErr == nil {
			sessionCtx := *gitCtx
			sessionCtx.Commits = commitDescriptions(commits)
			sessionCtx.CommitCount = len(commits)
			if len(commits) > 0 {
				sessionCtx.CommitStart = commits[0].SHA
				sessionCtx.CommitEnd = commits[len(commits)-1].SHA
			}
			result.Data.GitContext = &sessionCtx
		}

		if len(commits) > 0 {
			result.Data.CodeChanges = sessionCodeChanges(gitClient, repoRoot, sessionID, commits, ledgers, lineCache, isGenerated, log)
		}

		log.Debug().Str("session", sessionID).Msg("generated evidence")

		sessions = append(sessions, sessionEvidence{
			sessionID: sessionID,
			provider:  provider,
			evidence:  result,
			specs:     captures,
			skills:    skills,
		})
	}

	return sessions
}

// sessionCodeChanges collects the code changes of one session and attributes
// them. The diff stats come from the session's own commits. Use a SET-based
// API rather than a SHA range: when the session's commits are non-contiguous
// on the branch (e.g. interleaved with another session or human commits), a
// range diff would over-count by including the gap. The AI/human split of the
// added lines is the net contribution at the pushed commit (spec issue-3639
// R-003), with the human lines of the commits that joined the session (R-010).
// It returns nil when the diff cannot be read.
func sessionCodeChanges(gitClient tracegit.Client, repoRoot, sessionID string, commits []*state.CommitRecord, ledgers map[string]*state.AILineAttribution, cache *lineCache, isGenerated func(string) bool, log zerolog.Logger) *aicodingsession.CodeChanges {
	var shas []string
	for _, c := range commits {
		if slices.Contains(c.SessionIDs, sessionID) {
			shas = append(shas, c.SHA)
		}
	}

	codeChanges, err := gitClient.CodeChangesForCommits(repoRoot, shas)
	if err != nil {
		log.Debug().Err(err).Msg("could not collect code changes")

		return nil
	}

	attribution.FilterGenerated(codeChanges, isGenerated)

	// A legacy file keeps the range rule, which needs no blame. A file that a
	// later commit renamed is blamed under its path at HEAD (R-007).
	tip := make(map[string][]tracegit.BlameLine, len(codeChanges.Files))
	for _, f := range codeChanges.Files {
		if l := ledgers[sessionID]; l != nil && l.Legacy[f.Path] {
			continue
		}
		if lines, ok := cache.blame("HEAD", cache.headPath(shas, f.Path)); ok {
			tip[f.Path] = lines
		}
	}

	lines, complete := sessionCommitLines(sessionID, commits, cache)
	// A commit of the session that cannot be read has no lines in the split.
	// The line counts then keep the sum of the diff of each commit, so that
	// the lines of that commit still count.
	var diffCounts [][2]int
	diffAdded, diffRemoved := codeChanges.LinesAdded, codeChanges.LinesRemoved
	if !complete {
		for _, f := range codeChanges.Files {
			diffCounts = append(diffCounts, [2]int{f.LinesAdded, f.LinesRemoved})
		}
	}

	attribution.Enrich(sessionID, ledgers, lines, tip, codeChanges)
	attribution.SetAIGeneratedLines(codeChanges, ledgers[sessionID], isGenerated)

	if !complete {
		for i := range codeChanges.Files {
			codeChanges.Files[i].LinesAdded, codeChanges.Files[i].LinesRemoved = diffCounts[i][0], diffCounts[i][1]
		}
		codeChanges.LinesAdded, codeChanges.LinesRemoved = diffAdded, diffRemoved
	}

	return codeChanges
}

// sessionCommitLines returns the changed lines of each commit of a session,
// oldest first, with the sessions that the commit's record names. A commit
// that joined the session carries the lines that its replacing hunks added. A
// commit that cannot be read is left out.
//
// A commit of the session holds only the removed lines that no earlier commit
// of the session wrote, so that the removed lines are the net removals of the
// session (issue 3674). complete is false when a commit of the session cannot
// be read.
func sessionCommitLines(sessionID string, commits []*state.CommitRecord, cache *lineCache) (out []attribution.CommitLines, complete bool) {
	// changedBy counts, for each file, the commits of the session that
	// changed it. A file is keyed by its path at HEAD, so that a rename
	// between two commits keeps one key, and by its old path when a commit
	// renamed it. Commits can have the same timestamp, so their order is not
	// used.
	own := make(map[string]bool, len(commits))
	changedBy := make(map[string]int)
	complete = true
	for _, c := range commits {
		if !slices.Contains(c.SessionIDs, sessionID) {
			continue
		}
		own[c.SHA] = true
		lines, ok := cache.commit(c.SHA)
		if !ok {
			complete = false
			continue
		}
		keys := make(map[string]bool)
		for _, fl := range lines {
			keys[cache.pathAtHead(c.SHA, fl.Path)] = true
			if fl.OldPath != "" {
				keys[fl.OldPath] = true
			}
		}
		for k := range keys {
			changedBy[k]++
		}
	}

	out = make([]attribution.CommitLines, 0, len(commits))
	for _, c := range commits {
		lines, ok := cache.commit(c.SHA)
		if !ok {
			continue
		}

		cl := attribution.CommitLines{SHA: c.SHA, SessionIDs: c.SessionIDs, Files: lines}
		if own[c.SHA] {
			cl.Files = cache.withoutOwnRemovals(c.SHA, lines, own, changedBy)
		} else {
			// A joined commit with no added line still has to read as joined.
			cl.Joined = c.Joined[sessionID]
			if cl.Joined == nil {
				cl.Joined = map[string][]string{}
			}
		}
		out = append(out, cl)
	}

	return out, complete
}

// lineCache reads the lines of commits and the blame of files at HEAD, the
// commit that the push sends, each one time for all the sessions of a push.
type lineCache struct {
	client   tracegit.Client
	repoRoot string
	log      zerolog.Logger
	commits  map[string][]tracegit.FileLines
	blames   map[[2]string][]tracegit.BlameLine
	renames  map[string]map[string]string
}

func newLineCache(client tracegit.Client, repoRoot string, log zerolog.Logger) *lineCache {
	return &lineCache{
		client:   client,
		repoRoot: repoRoot,
		log:      log,
		commits:  make(map[string][]tracegit.FileLines),
		blames:   make(map[[2]string][]tracegit.BlameLine),
		renames:  make(map[string]map[string]string),
	}
}

// headPath returns the path at HEAD of a file that the last of the commits
// that changed it holds at path. A later commit can have renamed the file. It
// returns path when no commit can be read or the renames cannot be read.
func (c *lineCache) headPath(shas []string, path string) string {
	for _, sha := range slices.Backward(shas) {
		lines, ok := c.commit(sha)
		if !ok || !slices.ContainsFunc(lines, func(fl tracegit.FileLines) bool { return fl.Path == path }) {
			continue
		}

		return c.pathAtHead(sha, path)
	}

	return path
}

// pathAtHead returns the path at HEAD of a file that commit sha holds at path.
// A later commit can have renamed the file. It returns path when the renames
// cannot be read.
func (c *lineCache) pathAtHead(sha, path string) string {
	renames, ok := c.renames[sha]
	if !ok {
		var err error
		if renames, err = c.client.Renames(c.repoRoot, sha, "HEAD"); err != nil {
			c.log.Debug().Err(err).Str("sha", sha).Msg("could not read the renames since a commit")
		}
		c.renames[sha] = renames
	}
	if to, ok := renames[path]; ok {
		return to
	}

	return path
}

// commit returns the lines that a commit changed, and false when the commit
// cannot be read.
func (c *lineCache) commit(sha string) ([]tracegit.FileLines, bool) {
	if lines, ok := c.commits[sha]; ok {
		return lines, true
	}

	lines, err := c.client.CommitLines(c.repoRoot, sha)
	if err != nil {
		c.log.Debug().Err(err).Str("sha", sha).Msg("could not read the lines of a commit")

		return nil, false
	}
	c.commits[sha] = lines

	return lines, true
}

// blame returns the lines of a file at a revision with the commit that last
// wrote each, nil for a file that the revision does not hold, and false when
// the blame fails.
func (c *lineCache) blame(rev, path string) ([]tracegit.BlameLine, bool) {
	key := [2]string{rev, path}
	if lines, ok := c.blames[key]; ok {
		return lines, true
	}

	lines, err := c.client.Blame(c.repoRoot, rev, path)
	if err != nil {
		c.log.Debug().Err(err).Str("rev", rev).Str("file", path).Msg("could not blame a file; its net numbers fall back to the sum of its commits")

		return nil, false
	}
	c.blames[key] = lines

	return lines, true
}

// withoutOwnRemovals returns the lines of commit sha without the removed lines
// that a commit in own last wrote. The parent's blame names the commit that
// last wrote each removed line. Only a file that another commit in own
// changed (changedBy, see sessionCommitLines) can hold such lines, so only
// that file is blamed. A
// file whose parent cannot be blamed keeps all its removed lines. lines is
// not changed.
func (c *lineCache) withoutOwnRemovals(sha string, lines []tracegit.FileLines, own map[string]bool, changedBy map[string]int) []tracegit.FileLines {
	out := slices.Clone(lines)
	for i, fl := range out {
		// The parent holds the file under its old path.
		parentPath := fl.Path
		if fl.OldPath != "" {
			parentPath = fl.OldPath
		}
		// This commit counts once for each key of the file.
		if len(fl.Removed) == 0 || (changedBy[c.pathAtHead(sha, fl.Path)] < 2 && (fl.OldPath == "" || changedBy[fl.OldPath] < 2)) {
			continue
		}
		parent, ok := c.blame(sha+"^", parentPath)
		if !ok {
			continue
		}

		var removed []string
		for _, h := range fl.Hunks {
			for j, text := range h.Removed {
				if idx := h.OldStart - 1 + j; idx >= 0 && idx < len(parent) && own[parent[idx].SHA] {
					continue
				}
				removed = append(removed, text)
			}
		}
		out[i].Removed = removed
	}

	return out
}

// attachSessionEvidence adds the materials of each session to the attestation:
// its spec and skill materials first, so that the session material can record
// their digests, then the session itself. It returns the sessions that were
// added, and the spec files that each of them stored.
// noRedact disables secret redaction, for a trusted local store only (R-004);
// a push always passes false. It threads into both the spec/skill redactor here
// and, through the adder, the session transcript's own redaction.
func attachSessionEvidence(ctx context.Context, adder specMaterialAdder, store *state.Store, sessions []sessionEvidence, log zerolog.Logger, noRedact bool) (attestedSessions []string, attestedSpecs map[string][]string) {
	attestedSessions = make([]string, 0, len(sessions))
	attestedSpecs = make(map[string][]string, len(sessions))
	// One allocator for the whole attestation: names taken from the start of
	// a session ID can repeat across sessions, and a repeated name would
	// replace an earlier material.
	names := materials.NewNameAllocator(nil)
	for _, se := range sessions {
		redactor := newSpecRedactor(store.SpecRedactionDir(se.sessionID), noRedact)
		entries, warnings, stored, sources := attachSpecs(ctx, adder, redactor, names, se.sessionID, se.specs, log)
		se.evidence.Data.Warnings = append(se.evidence.Data.Warnings, warnings...)

		// Each image that the user pasted is a source too, after the sources
		// that the agent wrote (spec issue-3569).
		pasted, pastedWarnings, _, pastedSources := attachSpecs(ctx, adder, redactor, names, se.sessionID, pastedImageCaptures(se.provider, se.evidence, sources), log)
		entries = append(entries, pasted...)
		se.evidence.Data.Warnings = append(se.evidence.Data.Warnings, pastedWarnings...)
		// The pasted images are not files of the spec folder, so their names
		// are not kept for the next push.
		if sources == nil {
			sources = pointer.Sources{}
		}
		maps.Copy(sources, pastedSources)

		// The transcript keeps a pointer in place of each copy of a stored
		// spec file, before the session material is redacted.
		replaceSpecCopies(se.provider, se.evidence, sources, se.sessionID, log)

		// The skill entries come after the sources that the agent wrote.
		skillEntries, skillWarnings := attachSkills(ctx, adder, redactor, names, se.sessionID, se.skills, log)
		entries = append(entries, skillEntries...)
		se.evidence.Data.Spec = entries
		se.evidence.Data.Warnings = append(se.evidence.Data.Warnings, skillWarnings...)

		name := evidenceName(se.sessionID)
		if err := addSessionEvidence(ctx, adder, name, se.evidence); err != nil {
			// Warn, not debug: the session is left out of the attestation,
			// and this is the only place that says why.
			log.Warn().Err(err).Str("session", se.sessionID).Msg("could not add the evidence of an AI session; it is left out of the attestation")
			continue
		}
		attestedSessions = append(attestedSessions, se.sessionID)
		attestedSpecs[se.sessionID] = stored
		log.Debug().Str("session", se.sessionID).Str("name", name).Int("spec_entries", len(entries)).Msg("evidence added")
	}

	return attestedSessions, attestedSpecs
}

// logAttestedSessions reports one line per attested session. When the
// deployment has a UI dashboard configured the line points at the session's
// page, with the link inline so it reads as a sentence and stays clickable in
// a terminal. Without a dashboard the line still names the session, so the
// user gets confirmation of what was recorded either way.
// It returns the links it logged, so the caller can hand them to the agent
// hook that will show them to the user.
func logAttestedSessions(log zerolog.Logger, uiDashboardURL, orgName string, sessionIDs []string) []string {
	links := make([]string, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		// The link already ends in the session ID, so a session field
		// alongside it would only repeat itself in the rendered line.
		if url := buildSessionViewURL(uiDashboardURL, orgName, id); url != "" {
			log.Info().Msg(sessionLinkMessage(url))
			links = append(links, url)
			continue
		}
		log.Info().Str("session", id).Msg("Coding session attested")
	}

	return links
}

// sessionLinkMessage is the one place the user-facing wording lives, so the
// pre-push log line and the agent's notification cannot drift apart.
func sessionLinkMessage(url string) string {
	return "Coding Session Available at " + url
}

// addSessionEvidence writes one session's evidence to a temporary file and adds
// it to the attestation.
func addSessionEvidence(ctx context.Context, adder specMaterialAdder, name string, evidence *aicodingsession.Evidence) error {
	tmpFile, err := os.CreateTemp("", "chainloop-trace-*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()

	enc := json.NewEncoder(tmpFile)
	enc.SetIndent("", "  ")
	if err := enc.Encode(evidence); err != nil {
		_ = tmpFile.Close()

		return fmt.Errorf("write evidence: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("write evidence: %w", err)
	}

	_, err = adder.AddMaterial(ctx, name, tmpFile.Name(), "CHAINLOOP_AI_CODING_SESSION", nil)

	return err
}

// evidenceName returns the material name for a session evidence document.
// Format: ai-coding-session-<first 6 chars of session ID>. Underscores are
// replaced with hyphens because material names may only contain lowercase
// letters, numbers, and hyphens.
func evidenceName(sessionID string) string {
	short := sessionID
	if len(short) > 6 {
		short = short[:6]
	}

	return "ai-coding-session-" + strings.ReplaceAll(short, "_", "-")
}

// commitDescriptions returns commit strings in "SHA first_line_of_message" format.
func commitDescriptions(commits []*state.CommitRecord) []string {
	descs := make([]string, len(commits))
	for i, c := range commits {
		firstLine, _, _ := strings.Cut(c.Message, "\n")
		firstLine = strings.TrimSpace(firstLine)
		if firstLine != "" {
			descs[i] = c.SHA + " " + firstLine
		} else {
			descs[i] = c.SHA
		}
	}

	return descs
}

// resolvePushIdentity returns the project name, organization, and
// workflow name to use for an attestation push. Opts override
// .chainloop.yml; YAML fields fill in whatever opts left empty unless
// opts.IgnoreYAML is set, in which case the YAML is skipped entirely.
// Workflow always passes through ResolveWorkflowName so the default kicks in.
func resolvePushIdentity(repoRoot string, opts RunTracePushOpts) (project, org, workflow string) {
	project = opts.ProjectName
	org = opts.Organization
	workflow = opts.WorkflowName

	if !opts.IgnoreYAML && (project == "" || org == "" || workflow == "") {
		if yml := repositoryconfig.FindChainloopYML(repoRoot); yml != nil {
			if project == "" {
				project = yml.ProjectName
			}
			if org == "" {
				org = yml.Organization
			}
			if workflow == "" {
				workflow = yml.WorkflowName
			}
		}
	}

	return project, org, config.ResolveWorkflowName(workflow)
}

// drainPushStdin reads and discards pre-push stdin to avoid SIGPIPE.
func drainPushStdin() {
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
	}
}

// providerForSession resolves the trace.Provider that owns sessionID.
// Session records written before multi-provider support had no provider
// field and are attributed to trace.DefaultProviderName.
func providerForSession(records map[string]*state.SessionRecord, sessionID string) trace.Provider {
	name := trace.DefaultProviderName

	if rec, ok := records[sessionID]; ok && rec != nil && rec.Provider != "" {
		return providers.ByName(rec.Provider)
	}

	return providers.ByName(name)
}
