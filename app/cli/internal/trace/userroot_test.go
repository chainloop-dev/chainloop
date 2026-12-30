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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsUserLevelRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex-home"))
	t.Setenv("COPILOT_HOME", filepath.Join(home, "copilot-home"))

	project := filepath.Join(home, "projects", "demo")
	require.NoError(t, os.MkdirAll(project, 0o755))

	assert.True(t, IsUserLevelRoot(home))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, ".")))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, "codex-home")))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, "copilot-home")))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, ".codex")))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, ".copilot")))
	assert.False(t, IsUserLevelRoot(project))

	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	assert.True(t, IsUserLevelRoot(filepath.Join(home, ".codex")))
	assert.True(t, IsUserLevelRoot(filepath.Join(home, ".copilot")))

	link := filepath.Join(home, "link-to-project")
	require.NoError(t, os.Symlink(project, link))
	assert.False(t, IsUserLevelRoot(link))

	homeLink := filepath.Join(filepath.Dir(home), "home-link")
	require.NoError(t, os.Symlink(home, homeLink))
	assert.True(t, IsUserLevelRoot(homeLink))
}
