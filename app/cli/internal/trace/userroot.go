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

package trace

import (
	"os"
	"path/filepath"
)

// IsUserLevelRoot reports whether root resolves to the user's home directory
// or an agent-specific user-level configuration directory. Agent hooks must
// never be installed there: they would affect every project the agent opens.
func IsUserLevelRoot(root string) bool {
	resolved := canonicalPath(root)
	home := userHomeDir()
	candidates := []string{home}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".codex"),
			filepath.Join(home, ".copilot"),
		)
	}
	candidates = append(candidates, os.Getenv("CODEX_HOME"), os.Getenv("COPILOT_HOME"))
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if resolved == canonicalPath(candidate) {
			return true
		}
	}
	return false
}

func userHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func canonicalPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}
