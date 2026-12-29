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
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	fdiff "github.com/go-git/go-git/v6/plumbing/format/diff"
	"github.com/go-git/go-git/v6/plumbing/object"
)

// renameOptions find a rename that keeps at least half of the file, as git
// does by default.
var renameOptions = &object.DiffTreeOptions{DetectRenames: true, RenameScore: 50}

// CommitLines returns the lines that the commit added and removed, per file,
// against its first parent.
func (c *GoGitClient) CommitLines(repoRoot, sha string) ([]FileLines, error) {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, fmt.Errorf("get commit %s: %w", sha, err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("get tree of %s: %w", sha, err)
	}

	// A root commit has no parent, and its diff is against the empty tree.
	var baseTree *object.Tree
	parent, err := commit.Parents().Next()
	switch {
	case errors.Is(err, io.EOF):
	case err != nil:
		return nil, fmt.Errorf("get parent of %s: %w", sha, err)
	default:
		if baseTree, err = parent.Tree(); err != nil {
			return nil, fmt.Errorf("get parent tree of %s: %w", sha, err)
		}
	}

	changes, err := object.DiffTreeWithOptions(context.Background(), baseTree, tree, renameOptions)
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", sha, err)
	}
	patch, err := changes.Patch()
	if err != nil {
		return nil, fmt.Errorf("patch %s: %w", sha, err)
	}

	var out []FileLines
	for _, fp := range patch.FilePatches() {
		if fp.IsBinary() {
			continue
		}

		from, to := fp.Files()
		fl := FileLines{}
		switch {
		case to == nil:
			fl.Path = from.Path()
		case from != nil && from.Path() != to.Path():
			fl.Path, fl.OldPath = to.Path(), from.Path()
		default:
			fl.Path = to.Path()
		}

		// A hunk is a run of removed and added chunks between two equal ones.
		// oldLine is the line of the parent's file that the next chunk starts
		// at.
		oldLine := 1
		var cur *Hunk
		closeHunk := func() {
			if cur != nil {
				fl.Hunks = append(fl.Hunks, *cur)
				cur = nil
			}
		}
		for _, chunk := range fp.Chunks() {
			lines := splitLines(chunk.Content())
			switch chunk.Type() {
			case fdiff.Equal:
				closeHunk()
				oldLine += len(lines)
			case fdiff.Delete:
				if cur == nil {
					cur = &Hunk{OldStart: oldLine}
				}
				cur.Removed = append(cur.Removed, lines...)
				fl.Removed = append(fl.Removed, lines...)
				oldLine += len(lines)
			case fdiff.Add:
				if cur == nil {
					cur = &Hunk{OldStart: oldLine}
				}
				cur.Added = append(cur.Added, lines...)
				fl.Added = append(fl.Added, lines...)
			}
		}
		closeHunk()
		out = append(out, fl)
	}

	return out, nil
}

// Renames returns the new path of each file renamed between two revisions, by
// its old path.
func (c *GoGitClient) Renames(repoRoot, from, to string) (map[string]string, error) {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	trees := make([]*object.Tree, 0, 2)
	for _, rev := range []string{from, to} {
		hash, err := repo.ResolveRevision(plumbing.Revision(rev))
		if err != nil {
			return nil, fmt.Errorf("resolve %s: %w", rev, err)
		}
		commit, err := repo.CommitObject(*hash)
		if err != nil {
			return nil, fmt.Errorf("get commit %s: %w", rev, err)
		}
		tree, err := commit.Tree()
		if err != nil {
			return nil, fmt.Errorf("get tree of %s: %w", rev, err)
		}
		trees = append(trees, tree)
	}

	changes, err := object.DiffTreeWithOptions(context.Background(), trees[0], trees[1], renameOptions)
	if err != nil {
		return nil, fmt.Errorf("diff %s %s: %w", from, to, err)
	}

	out := make(map[string]string)
	for _, ch := range changes {
		if ch.From.Name != "" && ch.To.Name != "" && ch.From.Name != ch.To.Name {
			out[ch.From.Name] = ch.To.Name
		}
	}

	return out, nil
}

// FileAt returns the content of path at the commit, or nil when the commit
// does not hold it. sha can be any revision, such as HEAD.
func (c *GoGitClient) FileAt(repoRoot, sha, path string) ([]byte, error) {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	hash, err := repo.ResolveRevision(plumbing.Revision(sha))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", sha, err)
	}
	commit, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, fmt.Errorf("get commit %s: %w", sha, err)
	}

	file, err := commit.File(path)
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get %s at %s: %w", path, sha, err)
	}

	content, err := file.Contents()
	if err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", path, sha, err)
	}

	return []byte(content), nil
}

// FilesAt reads base content for multiple paths, keeping absent paths nil.
func (c *GoGitClient) FilesAt(repoRoot, sha string, paths []string) (map[string][]byte, error) {
	contents := make(map[string][]byte, len(paths))
	if len(paths) == 0 {
		return contents, nil
	}

	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	hash, err := repo.ResolveRevision(plumbing.Revision(sha))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", sha, err)
	}

	commit, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, fmt.Errorf("get commit %s: %w", sha, err)
	}

	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("get tree of %s: %w", sha, err)
	}

	for _, path := range paths {
		file, err := tree.File(path)
		if errors.Is(err, object.ErrFileNotFound) {
			contents[path] = nil
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get %s at %s: %w", path, sha, err)
		}

		content, err := file.Contents()
		if err != nil {
			return nil, fmt.Errorf("read %s at %s: %w", path, sha, err)
		}
		contents[path] = []byte(content)
	}

	return contents, nil
}

// PrepareCommitFiles opens the repository and resolves sha, its tree, and
// the requested paths once so subsequent size lookups, batch reads, and
// streaming reads avoid repeated revision and tree resolution.
func (c *GoGitClient) PrepareCommitFiles(repoRoot, sha string, paths []string) (CommitFileReader, error) {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	hash, err := repo.ResolveRevision(plumbing.Revision(sha))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", sha, err)
	}

	commit, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, fmt.Errorf("get commit %s: %w", sha, err)
	}

	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("get tree of %s: %w", sha, err)
	}

	files := make(map[string]*object.File, len(paths))
	for _, path := range paths {
		if _, seen := files[path]; seen {
			continue
		}
		file, err := tree.File(path)
		if errors.Is(err, object.ErrFileNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get %s at %s: %w", path, sha, err)
		}
		files[path] = file
	}

	return &goGitCommitFileReader{
		sha:   sha,
		files: files,
	}, nil
}

type goGitCommitFileReader struct {
	sha   string
	files map[string]*object.File
}

func (r *goGitCommitFileReader) Size(path string) (int64, bool) {
	file, ok := r.files[path]
	if !ok {
		return 0, false
	}

	return file.Size, true
}

func (r *goGitCommitFileReader) ReadBatch(paths []string) (map[string][]byte, error) {
	contents := make(map[string][]byte, len(paths))
	for _, path := range paths {
		file, ok := r.files[path]
		if !ok {
			contents[path] = nil
			continue
		}
		content, err := file.Contents()
		if err != nil {
			return nil, fmt.Errorf("read %s at %s: %w", path, r.sha, err)
		}
		contents[path] = []byte(content)
	}

	return contents, nil
}

func (r *goGitCommitFileReader) ReadFile(path string) ([]byte, error) {
	file, ok := r.files[path]
	if !ok {
		return nil, nil
	}
	content, err := file.Contents()
	if err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", path, r.sha, err)
	}

	return []byte(content), nil
}

func (r *goGitCommitFileReader) OpenFile(path string) (io.ReadCloser, error) {
	file, ok := r.files[path]
	if !ok {
		return nil, nil
	}
	reader, err := file.Reader()
	if err != nil {
		return nil, fmt.Errorf("open %s at %s: %w", path, r.sha, err)
	}

	return reader, nil
}

func (r *goGitCommitFileReader) Close() error {
	r.files = nil

	return nil
}

// CommitLines parses `git diff -U0` of the commit against its first parent.
func (c *ExecClient) CommitLines(repoRoot, sha string) ([]FileLines, error) {
	base := commitParentOrEmptyTree(repoRoot, sha)
	raw, err := gitRawOutput(repoRoot, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff",
		"-M", "-U0", base, sha)
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", sha, err)
	}
	patch := string(raw)

	var out []FileLines
	var cur *FileLines
	var hunk *Hunk
	var binary, inHunk bool
	closeHunk := func() {
		if cur != nil && hunk != nil {
			cur.Hunks = append(cur.Hunks, *hunk)
		}
		hunk = nil
	}
	flush := func() {
		closeHunk()
		if cur != nil && !binary {
			out = append(out, *cur)
		}
	}

	for _, line := range strings.Split(patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			cur, binary, inHunk = &FileLines{}, false, false

			continue
		}
		if cur == nil {
			continue
		}

		// Before the first hunk, the lines are headers. In a hunk, a removed
		// line that starts with "-- " looks like a header, so the two are kept
		// apart by position. Git ends a header path that holds a space with a
		// tab.
		if !inHunk {
			switch {
			case strings.HasPrefix(line, "--- a/"):
				cur.Path = strings.TrimSuffix(strings.TrimPrefix(line, "--- a/"), "\t")
			case strings.HasPrefix(line, "+++ b/"):
				cur.Path = strings.TrimSuffix(strings.TrimPrefix(line, "+++ b/"), "\t")
			// A rename with no changed line has no "---" and "+++" headers.
			case strings.HasPrefix(line, "rename from "):
				cur.OldPath = unquotePath(strings.TrimPrefix(line, "rename from "))
			case strings.HasPrefix(line, "rename to "):
				cur.Path = unquotePath(strings.TrimPrefix(line, "rename to "))
			case strings.HasPrefix(line, "Binary files "):
				binary = true
			case strings.HasPrefix(line, "@@"):
				inHunk = true
				hunk = &Hunk{OldStart: hunkOldStart(line)}
			}

			continue
		}

		switch {
		case strings.HasPrefix(line, "@@"):
			closeHunk()
			hunk = &Hunk{OldStart: hunkOldStart(line)}
		case strings.HasPrefix(line, "+"):
			cur.Added = append(cur.Added, line[1:])
			hunk.Added = append(hunk.Added, line[1:])
		case strings.HasPrefix(line, "-"):
			cur.Removed = append(cur.Removed, line[1:])
			hunk.Removed = append(hunk.Removed, line[1:])
		}
	}
	flush()

	return out, nil
}

// Renames reads `git diff --name-status` between two revisions, with rename
// detection on, whatever the configuration of the user says.
func (c *ExecClient) Renames(repoRoot, from, to string) (map[string]string, error) {
	raw, err := gitRawOutput(repoRoot, "diff", "--no-ext-diff", "-M", "--name-status", "-z", "--diff-filter=R", from, to)
	if err != nil {
		return nil, fmt.Errorf("diff %s %s: %w", from, to, err)
	}

	// Each rename is three fields: its status, the old path, and the new
	// path.
	fields := bytes.Split(bytes.TrimSuffix(raw, []byte{0}), []byte{0})
	out := make(map[string]string)
	for i := 0; i+2 < len(fields); i += 3 {
		out[string(fields[i+1])] = string(fields[i+2])
	}

	return out, nil
}

// unquotePath decodes a path that git wrote in quotes, with C escapes, as it
// does for a path with a control character or a quote in it.
func unquotePath(path string) string {
	if !strings.HasPrefix(path, `"`) {
		return path
	}
	if unquoted, err := strconv.Unquote(path); err == nil {
		return unquoted
	}

	return path
}

// hunkOldStart returns the first line of the parent's file that a hunk
// header "@@ -a,b +c,d @@" covers. A hunk that removes nothing gives a as the
// line before the insertion, so the hunk starts at a+1.
func hunkOldStart(header string) int {
	fields := strings.Fields(header)
	if len(fields) < 2 {
		return 0
	}

	start, count, hasCount := strings.Cut(strings.TrimPrefix(fields[1], "-"), ",")
	a, err := strconv.Atoi(start)
	if err != nil {
		return 0
	}
	if hasCount && count == "0" {
		return a + 1
	}

	return a
}

// FileAt returns the content of path at the commit, or nil when the commit
// does not hold it.
func (c *ExecClient) FileAt(repoRoot, sha, path string) ([]byte, error) {
	exists, err := pathAt(repoRoot, sha, path)
	if err != nil || !exists {
		return nil, err
	}

	out, err := gitRawOutput(repoRoot, "cat-file", "blob", sha+":"+path)
	if err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", path, sha, err)
	}

	return out, nil
}

// FilesAt reads base blobs in one Git process. Newline paths use FileAt
// because cat-file --batch separates queries by newline.
func (c *ExecClient) FilesAt(repoRoot, sha string, paths []string) (map[string][]byte, error) {
	contents := make(map[string][]byte, len(paths))
	if len(paths) == 0 {
		return contents, nil
	}
	if _, err := gitRawOutput(repoRoot, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err != nil {
		return nil, fmt.Errorf("resolve %s: %w", sha, err)
	}

	var input strings.Builder
	var batched []string
	for _, path := range paths {
		if strings.Contains(path, "\n") {
			content, err := c.FileAt(repoRoot, sha, path)
			if err != nil {
				return nil, fmt.Errorf("read %s at %s: %w", path, sha, err)
			}
			contents[path] = content
			continue
		}
		batched = append(batched, path)
		input.WriteString(sha)
		input.WriteByte(':')
		input.WriteString(path)
		input.WriteByte('\n')
	}
	if len(batched) == 0 {
		return contents, nil
	}

	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = repoRoot
	cmd.Stdin = strings.NewReader(input.String())
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read base blobs at %s: %w", sha, err)
	}
	for _, path := range batched {
		header, content, ok := bytes.Cut(out, []byte{'\n'})
		if !ok {
			return nil, fmt.Errorf("invalid base blob header for %s at %s", path, sha)
		}
		if string(header) == sha+":"+path+" missing" {
			contents[path] = nil
			out = content
			continue
		}
		fields := strings.Fields(string(header))
		if len(fields) != 3 {
			return nil, fmt.Errorf("invalid base blob header for %s at %s: %q", path, sha, header)
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size < 0 || size >= len(content) || content[size] != '\n' {
			return nil, fmt.Errorf("invalid base blob size for %s at %s: %q", path, sha, fields[2])
		}
		if fields[1] == plumbing.BlobObject.String() {
			contents[path] = content[:size]
		}
		out = content[size+1:]
	}

	return contents, nil
}

type execBlobMeta struct {
	oid  string
	size int64
}

// PrepareCommitFiles resolves sha and the blob object IDs and sizes for paths
// in one pass, returning a reader that reuses those resolved object IDs across
// batches and streaming reads without repeating revision or tree lookups.
func (c *ExecClient) PrepareCommitFiles(repoRoot, sha string, paths []string) (CommitFileReader, error) {
	if _, err := gitRawOutput(repoRoot, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err != nil {
		return nil, fmt.Errorf("resolve %s: %w", sha, err)
	}

	blobs := make(map[string]execBlobMeta, len(paths))
	if len(paths) == 0 {
		return &execCommitFileReader{
			repoRoot: repoRoot,
			sha:      sha,
			blobs:    blobs,
		}, nil
	}

	var input strings.Builder
	var batched []string
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}

		if strings.Contains(path, "\n") {
			exists, err := pathAt(repoRoot, sha, path)
			if err != nil {
				return nil, fmt.Errorf("stat %s at %s: %w", path, sha, err)
			}
			if !exists {
				continue
			}
			typ, err := gitRawOutput(repoRoot, "cat-file", "-t", sha+":"+path)
			if err != nil {
				return nil, fmt.Errorf("type %s at %s: %w", path, sha, err)
			}
			if strings.TrimSpace(string(typ)) != plumbing.BlobObject.String() {
				continue
			}
			oidOut, err := gitRawOutput(repoRoot, "rev-parse", "--verify", "--quiet", sha+":"+path)
			if err != nil {
				return nil, fmt.Errorf("resolve %s at %s: %w", path, sha, err)
			}
			sizeOut, err := gitRawOutput(repoRoot, "cat-file", "-s", sha+":"+path)
			if err != nil {
				return nil, fmt.Errorf("size %s at %s: %w", path, sha, err)
			}
			size, err := strconv.ParseInt(strings.TrimSpace(string(sizeOut)), 10, 64)
			if err != nil || size < 0 {
				return nil, fmt.Errorf("invalid base blob size for %s at %s: %q", path, sha, sizeOut)
			}
			blobs[path] = execBlobMeta{
				oid:  strings.TrimSpace(string(oidOut)),
				size: size,
			}
			continue
		}

		batched = append(batched, path)
		input.WriteString(sha)
		input.WriteByte(':')
		input.WriteString(path)
		input.WriteByte('\n')
	}

	if len(batched) > 0 {
		cmd := exec.Command("git", "cat-file", "--batch-check")
		cmd.Dir = repoRoot
		cmd.Stdin = strings.NewReader(input.String())
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("stat base blobs at %s: %w", sha, err)
		}
		for _, path := range batched {
			line, rest, ok := bytes.Cut(out, []byte{'\n'})
			if !ok {
				return nil, fmt.Errorf("invalid base blob header for %s at %s", path, sha)
			}
			out = rest
			if string(line) == sha+":"+path+" missing" {
				continue
			}
			fields := strings.Fields(string(line))
			if len(fields) != 3 {
				return nil, fmt.Errorf("invalid base blob header for %s at %s: %q", path, sha, line)
			}
			size, err := strconv.ParseInt(fields[2], 10, 64)
			if err != nil || size < 0 {
				return nil, fmt.Errorf("invalid base blob size for %s at %s: %q", path, sha, fields[2])
			}
			if fields[1] == plumbing.BlobObject.String() {
				blobs[path] = execBlobMeta{
					oid:  fields[0],
					size: size,
				}
			}
		}
	}

	return &execCommitFileReader{
		repoRoot: repoRoot,
		sha:      sha,
		blobs:    blobs,
	}, nil
}

type execCommitFileReader struct {
	repoRoot string
	sha      string
	blobs    map[string]execBlobMeta
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      *bufio.Reader
}

func (r *execCommitFileReader) Size(path string) (int64, bool) {
	meta, ok := r.blobs[path]
	if !ok {
		return 0, false
	}

	return meta.size, true
}

func (r *execCommitFileReader) ensureBatchProcess() error {
	if r.cmd != nil {
		return nil
	}

	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = r.repoRoot
	in, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("git cat-file stdin: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return fmt.Errorf("git cat-file stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return fmt.Errorf("start git cat-file: %w", err)
	}

	r.cmd = cmd
	r.in = in
	r.out = bufio.NewReader(out)

	return nil
}

func (r *execCommitFileReader) resetBatchProcess() {
	if r.in != nil {
		_ = r.in.Close()
	}
	if r.cmd != nil {
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		_ = r.cmd.Wait()
	}
	r.cmd = nil
	r.in = nil
	r.out = nil
}

func (r *execCommitFileReader) ReadBatch(paths []string) (map[string][]byte, error) {
	contents := make(map[string][]byte, len(paths))
	var toQuery []string
	for _, path := range paths {
		if _, ok := r.blobs[path]; !ok {
			contents[path] = nil
			continue
		}
		toQuery = append(toQuery, path)
	}
	if len(toQuery) == 0 {
		return contents, nil
	}

	if err := r.ensureBatchProcess(); err != nil {
		return nil, err
	}

	for _, path := range toQuery {
		meta := r.blobs[path]
		if _, err := fmt.Fprintf(r.in, "%s\n", meta.oid); err != nil {
			r.resetBatchProcess()
			return nil, fmt.Errorf("write git cat-file request for %s: %w", path, err)
		}

		header, err := r.out.ReadString('\n')
		if err != nil {
			r.resetBatchProcess()
			return nil, fmt.Errorf("read base blob header for %s at %s: %w", path, r.sha, err)
		}
		header = strings.TrimSuffix(header, "\n")
		if strings.HasSuffix(header, " missing") {
			contents[path] = nil
			continue
		}
		fields := strings.Fields(header)
		if len(fields) != 3 {
			r.resetBatchProcess()
			return nil, fmt.Errorf("invalid base blob header for %s at %s: %q", path, r.sha, header)
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 || size != meta.size || size > int64(int(^uint(0)>>1)-1) {
			r.resetBatchProcess()
			return nil, fmt.Errorf("invalid base blob size for %s at %s: %q", path, r.sha, fields[2])
		}
		content := make([]byte, int(size)+1)
		if _, err := io.ReadFull(r.out, content); err != nil {
			r.resetBatchProcess()
			return nil, fmt.Errorf("read base blob %s at %s: %w", path, r.sha, err)
		}
		if content[size] != '\n' {
			r.resetBatchProcess()
			return nil, fmt.Errorf("invalid base blob terminator for %s at %s", path, r.sha)
		}
		if fields[1] == plumbing.BlobObject.String() {
			contents[path] = content[:size]
		}
	}

	return contents, nil
}

func (r *execCommitFileReader) ReadFile(path string) ([]byte, error) {
	meta, ok := r.blobs[path]
	if !ok {
		return nil, nil
	}

	out, err := gitRawOutput(r.repoRoot, "cat-file", "blob", meta.oid)
	if err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", path, r.sha, err)
	}

	return out, nil
}

func (r *execCommitFileReader) OpenFile(path string) (io.ReadCloser, error) {
	meta, ok := r.blobs[path]
	if !ok {
		return nil, nil
	}

	cmd := exec.Command("git", "cat-file", "blob", meta.oid)
	cmd.Dir = r.repoRoot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("pipe %s at %s: %w", path, r.sha, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", path, r.sha, err)
	}

	return &cmdReadCloser{
		rc:     stdout,
		cmd:    cmd,
		stderr: &stderr,
		label:  fmt.Sprintf("%s at %s", path, r.sha),
	}, nil
}

func (r *execCommitFileReader) Close() error {
	var err error
	if r.in != nil {
		_ = r.in.Close()
	}
	if r.cmd != nil {
		err = r.cmd.Wait()
	}
	r.cmd = nil
	r.in = nil
	r.out = nil
	r.blobs = nil

	return err
}

type cmdReadCloser struct {
	rc     io.ReadCloser
	cmd    *exec.Cmd
	stderr *bytes.Buffer
	label  string
	eof    bool
	closed bool
}

func (c *cmdReadCloser) Read(p []byte) (int, error) {
	n, err := c.rc.Read(p)
	if errors.Is(err, io.EOF) {
		c.eof = true
	}

	return n, err
}

func (c *cmdReadCloser) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true

	closeErr := c.rc.Close()
	if !c.eof && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	waitErr := c.cmd.Wait()
	if !c.eof {
		return closeErr
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(c.stderr.String()); msg != "" {
			return fmt.Errorf("read %s: %w (%s)", c.label, waitErr, msg)
		}

		return fmt.Errorf("read %s: %w", c.label, waitErr)
	}

	return closeErr
}

// pathAt reports whether the commit holds path, without reading its content.
// An error means the commit does not resolve.
func pathAt(repoRoot, sha, path string) (bool, error) {
	if _, err := gitRawOutput(repoRoot, "rev-parse", "--verify", "--quiet", sha+"^{commit}"); err != nil {
		return false, fmt.Errorf("resolve %s: %w", sha, err)
	}
	if _, err := gitRawOutput(repoRoot, "cat-file", "-e", sha+":"+path); err != nil {
		return false, nil //nolint:nilerr // the commit resolves, so a failure here means the path is absent
	}

	return true, nil
}

// gitRawOutput runs git and returns its output unchanged. gitOutput trims
// it, which would change file content.
func gitRawOutput(repoRoot string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = repoRoot

	return cmd.Output()
}

// splitLines splits text into lines without their line ends. A final line
// with no newline is a line too, and empty text has no lines.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}

	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\n")
	}

	return lines
}

// Blame returns the last writer of each line of path at rev. On a long history
// it is many times slower than the git binary, which is why NewGitClient
// prefers the exec client.
func (c *GoGitClient) Blame(repoRoot, rev, path string) ([]BlameLine, error) {
	return goGitBlame(repoRoot, rev, path)
}

// Blame returns the last writer of each line of path at rev.
func (c *ExecClient) Blame(repoRoot, rev, path string) ([]BlameLine, error) {
	return blamePorcelain(repoRoot, rev, path)
}

// blamePorcelain runs `git blame --porcelain` and reads the commit and the
// text of each line. A path that rev does not hold has no lines.
func blamePorcelain(repoRoot, rev, path string) ([]BlameLine, error) {
	exists, err := pathAt(repoRoot, rev, path)
	if err != nil || !exists {
		return nil, err
	}

	raw, err := gitRawOutput(repoRoot, "blame", "--porcelain", rev, "--", path)
	if err != nil {
		return nil, fmt.Errorf("blame %s at %s: %w", path, rev, err)
	}

	// Each line starts with a header "<sha> <orig> <final> [<count>]",
	// followed on the first use of a commit by key-value lines, and ends with
	// its text after a tab.
	var out []BlameLine
	var sha string
	for _, line := range strings.Split(string(raw), "\n") {
		if text, ok := strings.CutPrefix(line, "\t"); ok {
			out = append(out, BlameLine{SHA: sha, Text: text})
			continue
		}
		if fields := strings.Fields(line); len(fields) >= 3 && len(fields[0]) == 40 && isHex(fields[0]) {
			sha = fields[0]
		}
	}

	return out, nil
}

// goGitBlame blames with go-git.
func goGitBlame(repoRoot, rev, path string) ([]BlameLine, error) {
	repo, err := openRepo(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	hash, err := repo.ResolveRevision(plumbing.Revision(rev))
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", rev, err)
	}
	commit, err := repo.CommitObject(*hash)
	if err != nil {
		return nil, fmt.Errorf("get commit %s: %w", rev, err)
	}
	if _, err := commit.File(path); errors.Is(err, object.ErrFileNotFound) {
		return nil, nil
	}

	res, err := gogit.Blame(commit, path)
	if err != nil {
		return nil, fmt.Errorf("blame %s at %s: %w", path, rev, err)
	}

	out := make([]BlameLine, 0, len(res.Lines))
	for _, l := range res.Lines {
		out = append(out, BlameLine{SHA: l.Hash.String(), Text: l.Text})
	}

	return out, nil
}

// isHex reports whether s holds only lowercase hexadecimal digits.
func isHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}

	return true
}
