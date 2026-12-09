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

	"github.com/stretchr/testify/require"
)

const oldOrganizationName = "old"

func TestOrganizationUpdateRejectsCombinedRename(t *testing.T) {
	cmd := newOrganizationUpdateCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs([]string{"--name", oldOrganizationName, "--new-name", "new", "--block=false"})

	require.ErrorContains(t, cmd.Execute(), "none of the others can be")
}

func TestOrganizationUpdateCanDeclineRename(t *testing.T) {
	input, err := os.Open(os.DevNull)
	require.NoError(t, err)
	previousInput, previousYes := os.Stdin, flagYes
	t.Cleanup(func() {
		os.Stdin, flagYes = previousInput, previousYes
		require.NoError(t, input.Close())
	})
	os.Stdin, flagYes = input, false

	cmd := newOrganizationUpdateCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs([]string{"--name", oldOrganizationName, "--new-name", "new"})

	require.ErrorContains(t, cmd.Execute(), "organization rename canceled")
}

func TestRenameSavedOrganizationIgnoresOverrides(t *testing.T) {
	t.Setenv("CHAINLOOP_ORGANIZATION", oldOrganizationName)
	t.Setenv("CHAINLOOP_INSECURE", "true")

	for _, saved := range []string{oldOrganizationName, "unrelated"} {
		t.Run(saved, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			contents := "organization = '" + saved + "'\ninsecure = false\n"
			require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
			require.NoError(t, renameSavedOrganization(path, oldOrganizationName, "new"))

			data, err := os.ReadFile(path)
			require.NoError(t, err)
			if saved == "unrelated" {
				require.Equal(t, contents, string(data))
				return
			}
			require.Contains(t, string(data), "organization = 'new'")
			require.Contains(t, string(data), "insecure = false")
		})
	}
}
