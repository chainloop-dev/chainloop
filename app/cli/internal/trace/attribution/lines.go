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

package attribution

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chainloop-dev/chainloop/app/cli/internal/trace/state"
)

// Fingerprint returns the content key of one line. Whitespace is dropped
// before hashing, so a line that a change only re-indented keeps its key, and
// with it its owner (D-008).
func Fingerprint(line string) string {
	stripped := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}

		return r
	}, line)

	sum := sha256.Sum256([]byte(stripped))

	// 8 bytes keep the ledger small. A collision only matters between lines
	// of the same file, where it is negligible.
	return hex.EncodeToString(sum[:8])
}

// FingerprintLines returns the fingerprint of each line of content, in order.
func FingerprintLines(content []byte) []string {
	lines := splitLines(string(content))
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, Fingerprint(l))
	}

	return out
}

// FingerprintReader streams content from r and counts the fingerprint of each
// line without buffering the entire input in memory.
func FingerprintReader(r io.Reader) (state.LineCounts, error) {
	counts := state.LineCounts{}
	if err := scanLineFingerprints(r, func(fp string) {
		counts.Add(fp)
	}); err != nil {
		return nil, err
	}

	return counts, nil
}

// FingerprintMatchingReader streams content from r and counts only line
// fingerprints present in candidates, capping each fingerprint's count at
// candidates[fp]. Memory usage is bounded by len(candidates) rather than the
// number of distinct lines in r.
func FingerprintMatchingReader(r io.Reader, candidates state.LineCounts) (state.LineCounts, error) {
	counts := make(state.LineCounts)
	if len(candidates) == 0 {
		return counts, nil
	}

	if err := scanLineFingerprints(r, func(fp string) {
		limit, ok := candidates[fp]
		if !ok || limit <= 0 {
			return
		}
		if counts[fp] < limit {
			counts[fp]++
		}
	}); err != nil {
		return nil, err
	}

	return counts, nil
}

func scanLineFingerprints(r io.Reader, visit func(fp string)) error {
	br := bufio.NewReaderSize(r, 32*1024)
	h := sha256.New()
	var buf [utf8.UTFMax]byte
	hasLineBytes := false

	for {
		ru, _, err := br.ReadRune()
		if err != nil && err != io.EOF {
			return err
		}
		if err == io.EOF {
			if hasLineBytes {
				visit(hex.EncodeToString(h.Sum(nil)[:8]))
			}
			return nil
		}
		if ru == '\n' {
			visit(hex.EncodeToString(h.Sum(nil)[:8]))
			h.Reset()
			hasLineBytes = false
			continue
		}
		hasLineBytes = true
		if !unicode.IsSpace(ru) {
			n := utf8.EncodeRune(buf[:], ru)
			_, _ = h.Write(buf[:n])
		}
	}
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
