//
// Copyright 2025-2026 The Chainloop Authors.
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

package materials

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/casclient"
	"github.com/chainloop-dev/chainloop/pkg/prinfo"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChainloopPRInfoCrafter_Validation(t *testing.T) {
	testCases := []struct {
		name    string
		data    *prinfo.Evidence
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid GitHub PR",
			data: prinfo.NewEvidence(prinfo.Data{
				Platform:     "github",
				Type:         "pull_request",
				Number:       "123",
				Title:        "Test PR",
				Description:  "Test description",
				SourceBranch: "feature",
				TargetBranch: "main",
				URL:          "https://github.com/org/repo/pull/123",
				Author:       &prinfo.Author{Login: "testuser", Type: "User"},
			}),
			wantErr: false,
		},
		{
			name: "valid GitLab MR minimal",
			data: prinfo.NewEvidence(prinfo.Data{
				Platform: "gitlab",
				Type:     "merge_request",
				Number:   "456",
				URL:      "https://gitlab.com/org/repo/-/merge_requests/456",
			}),
			wantErr: false,
		},
		{
			name: "invalid platform",
			data: prinfo.NewEvidence(prinfo.Data{
				Platform: "bitbucket", // Invalid platform
				Type:     "pull_request",
				Number:   "123",
				URL:      "https://bitbucket.org/org/repo/pull/123",
			}),
			wantErr: true,
		},
		{
			name: "missing required field: platform",
			data: &prinfo.Evidence{
				ID:     prinfo.EvidenceID,
				Schema: prinfo.EvidenceSchemaURL,
				Data: prinfo.Data{
					// Platform is missing
					Type:   "pull_request",
					Number: "123",
					URL:    "https://github.com/org/repo/pull/123",
				},
			},
			wantErr: true,
		},
		{
			name: "missing required field: url",
			data: prinfo.NewEvidence(prinfo.Data{
				Platform: "github",
				Type:     "pull_request",
				Number:   "123",
				// URL is missing
			}),
			wantErr: true,
		},
		{
			name: "invalid type value",
			data: prinfo.NewEvidence(prinfo.Data{
				Platform: "github",
				Type:     "issue", // Invalid type
				Number:   "123",
				URL:      "https://github.com/org/repo/pull/123",
			}),
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Marshal the data field to validate it
			dataBytes, err := json.Marshal(tc.data.Data)
			require.NoError(t, err)

			var rawData interface{}
			err = json.Unmarshal(dataBytes, &rawData)
			require.NoError(t, err)

			// Validate the data against JSON schema
			err = prinfo.Validate(rawData, prinfo.LatestVersion)

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestChainloopPRInfoCrafter_BackwardCompat(t *testing.T) {
	// Old string author format should still validate against v1.3
	oldFormatJSON := `{
		"platform": "github",
		"type": "pull_request",
		"number": "123",
		"url": "https://github.com/org/repo/pull/123",
		"author": "testuser"
	}`

	var rawData interface{}
	err := json.Unmarshal([]byte(oldFormatJSON), &rawData)
	require.NoError(t, err)

	err = prinfo.Validate(rawData, prinfo.LatestVersion)
	require.NoError(t, err)

	// New object author format should also validate against v1.3
	newFormatJSON := `{
		"platform": "github",
		"type": "pull_request",
		"number": "123",
		"url": "https://github.com/org/repo/pull/123",
		"author": {"login": "dependabot[bot]", "type": "Bot"}
	}`

	err = json.Unmarshal([]byte(newFormatJSON), &rawData)
	require.NoError(t, err)

	err = prinfo.Validate(rawData, prinfo.LatestVersion)
	require.NoError(t, err)
}

func TestChainloopPRInfoCrafter_InvalidJSON(t *testing.T) {
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "invalid.json")

	// Write invalid JSON
	err := os.WriteFile(tmpFile, []byte(`{invalid json}`), 0600)
	require.NoError(t, err)

	// Read and try to unmarshal
	f, err := os.ReadFile(tmpFile)
	require.NoError(t, err)

	var v prinfo.Evidence
	err = json.Unmarshal(f, &v)
	require.Error(t, err)
}

func TestChainloopPRInfoCrafter_WrongMaterialType(t *testing.T) {
	logger := zerolog.Nop()

	schema := &schemaapi.CraftingSchema_Material{
		Type: schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON, // Wrong type
	}

	_, err := NewChainloopPRInfoCrafter(schema, nil, &logger)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "material type is not chainloop_pr_info")
}

func TestChainloopPRInfoCrafter_PIIRedaction(t *testing.T) {
	const evidence = `{"chainloop.material.evidence.id":"CHAINLOOP_PR_INFO","schema":"https://schemas.chainloop.dev/prinfo/1.3/pr-info.schema.json",` +
		`"data":{"platform":"github","type":"pull_request","number":"1","url":"https://github.com/org/repo/pull/1",` +
		`"author":{"login":"jdoe","type":"User"},"reviewers":[{"login":"asmith","type":"User","requested":true,"review_status":"APPROVED"}]}}`

	testCases := []struct {
		name   string
		redact bool
	}{
		{name: "redaction on stores the redacted content", redact: true},
		{name: "redaction off stores the file as it is"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pr-info.json")
			require.NoError(t, os.WriteFile(path, []byte(evidence), 0600))

			logger := zerolog.Nop()
			schema := &schemaapi.CraftingSchema_Material{Name: "pr", Type: schemaapi.CraftingSchema_Material_CHAINLOOP_PR_INFO}
			crafter, err := NewChainloopPRInfoCrafter(schema, &casclient.CASBackend{Name: "inline"}, &logger, WithPRInfoPIIRedaction(tc.redact))
			require.NoError(t, err)

			got, err := crafter.Craft(context.TODO(), path)
			require.NoError(t, err)

			stored := got.Material.GetArtifact().GetContent()
			_, marked := got.Material.Annotations[api.AnnotationMaterialPIIRedacted]
			assert.Equal(t, tc.redact, marked)
			if !tc.redact {
				assert.Equal(t, evidence, string(stored))
				assert.Nil(t, got.Content)
				return
			}

			// policies get the same bytes that are stored
			assert.Equal(t, stored, got.Content)

			var ev prinfo.Evidence
			require.NoError(t, json.Unmarshal(stored, &ev))
			assert.Equal(t, &prinfo.Author{Login: envredaction.RedactedValue, Type: "User"}, ev.Data.Author)
			assert.Equal(t, []prinfo.Reviewer{{Login: envredaction.RedactedValue, Type: "User", Requested: true, ReviewStatus: "APPROVED"}}, ev.Data.Reviewers)
			assert.Equal(t, "https://github.com/org/repo/pull/1", ev.Data.URL)
		})
	}
}
