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

package claude

import (
	"strings"
	"unicode/utf16"
)

// encodeCWDForClaudePath encodes a directory path the way Claude Code does for
// project directories: every character that is not an ASCII letter or digit
// becomes "-". Separators and dots are not the only ones; an underscore or a
// space is replaced too. Claude Code replaces UTF-16 code units, so a
// character outside the Basic Multilingual Plane (an emoji, for example)
// becomes two dashes.
// Example: /Users/me/projects/myrepo -> -Users-me-projects-myrepo
// Example: /home/user/project/.claude/worktrees/my_name -> -home-user-project--claude-worktrees-my-name
func encodeCWDForClaudePath(cwd string) string {
	var b strings.Builder
	b.Grow(len(cwd))

	for _, r := range cwd {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case utf16.RuneLen(r) == 2:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}

	return b.String()
}
