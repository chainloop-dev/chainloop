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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEncodeCWDForClaudePath(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"/Users/me/projects/myrepo", "-Users-me-projects-myrepo"},
		{"/tmp/test", "-tmp-test"},
		{"/a/b/c/d", "-a-b-c-d"},
		{"/home/user/project/.claude/worktrees/name", "-home-user-project--claude-worktrees-name"},
		{"/home/user/.config/test", "-home-user--config-test"},
		// Claude Code replaces every character that is not a letter or a
		// digit, not only separators and dots.
		{"/home/user/project/.claude/worktrees/bridge_cse_01WNq", "-home-user-project--claude-worktrees-bridge-cse-01WNq"},
		{"/home/user/my project", "-home-user-my-project"},
		{"/home/user/a~b+c@d", "-home-user-a-b-c-d"},
		{"/home/user/café", "-home-user-caf-"},
		// Claude Code replaces UTF-16 code units, so a character outside the
		// Basic Multilingual Plane, such as an emoji, becomes two dashes.
		{"/work/😀/repo", "-work----repo"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.expected, encodeCWDForClaudePath(tt.input))
	}
}
