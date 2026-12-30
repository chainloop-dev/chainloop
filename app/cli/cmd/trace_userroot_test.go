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

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTraceInitRefusesHomeRepository(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	gitInit(t, home)

	err := runTraceInit(t, home, "--local", "--claude")
	require.ErrorContains(t, err, "refusing to install agent hooks in user-level directory")

	_, statErr := os.Stat(filepath.Join(home, ".claude", "settings.json"))
	assert.True(t, os.IsNotExist(statErr), "trace init must not write user-level hooks")
}

func TestTraceRunRefusesHomeDirectory(t *testing.T) {
	t.Run("outside a git repository", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)

		err := runTraceRun(t, home, "--local", "--claude", "--", "true")
		require.ErrorContains(t, err, "refusing to install agent hooks in user-level directory")
	})

	t.Run("inside a git repository rooted at home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		gitInit(t, home)

		err := runTraceRun(t, home, "--local", "--claude", "--", "true")
		require.ErrorContains(t, err, "refusing to install agent hooks in user-level directory")
	})
}
