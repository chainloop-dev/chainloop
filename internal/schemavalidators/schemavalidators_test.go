//
// Copyright 2024-2026 The Chainloop Authors.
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

package schemavalidators_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/chainloop-dev/chainloop/internal/schemavalidators"
	"github.com/stretchr/testify/require"
)

func TestValidateCycloneDX1_5(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "invalid sbom format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties: 'bomFormat', 'specVersion'",
		},
		{
			name:     "invalid clycondx format",
			filePath: "./testdata/openvex_v0.2.0.json",
			wantErr:  "missing properties: 'bomFormat', 'specVersion'",
		},
		{
			name:     "1.4 version",
			filePath: "./testdata/sbom.cyclonedx.json",
		},
		{
			name:     "1.5 version",
			filePath: "./testdata/sbom.cyclonedx-1.5.json",
		},
		{
			name:     "1.6 version error when parsing 1.6 specific fields",
			filePath: "./testdata/sbom.cyclonedx-1.6.json",
			wantErr:  "value must be one of \"application\", \"framework\", \"library\",",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v interface{}
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateCycloneDX(v, "1.5")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestValidateCycloneDX1_6(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "invalid sbom format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  " missing properties: 'bomFormat', 'specVersion'",
		},
		{
			name:     "invalid clycondx format",
			filePath: "./testdata/openvex_v0.2.0.json",
			wantErr:  "missing properties: 'bomFormat', 'specVersion'",
		},
		{
			name:     "1.4 version",
			filePath: "./testdata/sbom.cyclonedx.json",
		},
		{
			name:     "1.5 version",
			filePath: "./testdata/sbom.cyclonedx-1.5.json",
		},
		{
			name:     "1.6 version",
			filePath: "./testdata/sbom.cyclonedx-1.6.json",
		},
		{
			name:     "1.6 version with duplicated element",
			filePath: "./testdata/sbom.cyclonedx-duplicated.json",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v interface{}
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateCycloneDX(v, "1.6")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestValidateCSAF_2_0(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "invalid sbom format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties: 'document'",
		},
		{
			name:     "invalid csaf format",
			filePath: "./testdata/openvex_v0.2.0.json",
			wantErr:  "missing properties: 'document'",
		},
		{
			name:     "2.0 vex",
			filePath: "./testdata/csaf_vex_v0.2.0.json",
		},
		{
			name:     "2.0 security advisory",
			filePath: "./testdata/csaf_security_advisory.json",
		},
		{
			name:     "2.0 informational advisory",
			filePath: "./testdata/csaf_informational_advisory.json",
		},
		{
			name:     "2.0 security incident response",
			filePath: "./testdata/csaf_security_incident_response.json",
		},
		{
			name:     "2.1 vex",
			filePath: "./testdata/csaf_vex_v0.2.1.json",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v interface{}
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateCSAF(v)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestValidateRunnerContext(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "0.1 GitHub branch protection",
			filePath: "./testdata/runner_context_branches-v0.1.json",
		},
		{
			name:     "0.1 GitHub rulesets",
			filePath: "./testdata/runner_context_rulesets-v0.1.json",
		},
		{
			name:     "0.1 GitLab no protection",
			filePath: "./testdata/runner_context_gitlab_no_protection-v0.1.json",
		},
		{
			name:     "invalid Chainloop runner context - missing meta",
			filePath: "./testdata/runner_context_missing-meta-v0.1.json",
			wantErr:  "missing properties: 'meta'",
		},
		{
			name:     "invalid Chainloop runner context - missing data",
			filePath: "./testdata/runner_context_missing-data-v0.1.json",
			wantErr:  "missing properties: 'data'",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v interface{}
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateChainloopRunnerContext(v, "")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestValidateAICodingSession(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "valid coding session",
			filePath: "./testdata/ai_coding_session_valid.json",
		},
		{
			name:     "missing required fields",
			filePath: "./testdata/ai_coding_session_missing_required.json",
			wantErr:  "missing properties",
		},
		{
			name:     "completely wrong format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v any
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateAICodingSession(v, "")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

// TestValidateAICodingSessionMode covers session.mode, which records how
// `chainloop trace` was driven. It is optional — an absent mode means "coding" —
// and deliberately unconstrained beyond being a string, so that modes added
// later need no schema version bump.
func TestValidateAICodingSessionMode(t *testing.T) {
	loadPayload := func(t *testing.T) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_coding_session_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		return payload
	}

	session := func(t *testing.T, payload map[string]any) map[string]any {
		t.Helper()
		s, ok := payload["session"].(map[string]any)
		require.True(t, ok)
		return s
	}

	t.Run("the fixture validates without a mode", func(t *testing.T) {
		payload := loadPayload(t)
		require.NotContains(t, session(t, payload), "mode")
		require.NoError(t, schemavalidators.ValidateAICodingSession(payload, ""))
	})

	accepted := []struct {
		name string
		mode string
	}{
		{name: "coding", mode: "coding"},
		{name: "generic", mode: "generic"},
		{name: "a mode this schema version predates", mode: "spec"},
	}

	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			session(t, payload)["mode"] = tc.mode
			require.NoError(t, schemavalidators.ValidateAICodingSession(payload, ""))
		})
	}

	rejected := []struct {
		name  string
		key   string
		value any
	}{
		{name: "a non-string mode", key: "mode", value: 3},
		{name: "an unknown sibling of mode", key: "modality", value: "coding"},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			session(t, payload)[tc.key] = tc.value
			require.Error(t, schemavalidators.ValidateAICodingSession(payload, ""))
		})
	}
}

// TestValidateAICodingSessionSpec covers data.spec, the references to the
// sources a session was built from. It is optional, it is a list because one session can be built
// from a ticket and a design document at once, and its kind is deliberately
// unconstrained beyond being a string so that kinds added later need no schema
// version bump.
func TestValidateAICodingSessionSpec(t *testing.T) {
	const (
		capturedAt = "2026-09-16T10:12:03Z"
		keyKind    = "kind"
		keyDigest  = "digest"
		keyURI     = "uri"
		keyRole    = "role"
		digest     = "sha256:3f786850e387550fdab836ed7e6dc881de23001b4a7b8f6d7e1a3d5c9b2e4f10"
	)

	loadPayload := func(t *testing.T) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_coding_session_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		return payload
	}

	entry := func(overrides map[string]any) map[string]any {
		e := map[string]any{keyKind: "text", keyDigest: digest, "captured_at": capturedAt}
		for k, v := range overrides {
			if v == nil {
				delete(e, k)
				continue
			}
			e[k] = v
		}
		return e
	}

	t.Run("the fixture validates without a spec", func(t *testing.T) {
		payload := loadPayload(t)
		require.NotContains(t, payload, "spec")
		require.NoError(t, schemavalidators.ValidateAICodingSession(payload, ""))
	})

	accepted := []struct {
		name string
		spec any
	}{
		{name: "no entries", spec: []any{}},
		{name: "the minimum an entry needs", spec: []any{entry(nil)}},
		{name: "an entry naming its source", spec: []any{
			entry(map[string]any{keyKind: "ticket", keyURI: "https://linear.app/chainloop/issue/PFM-7289"}),
		}},
		{name: "one session built from several sources", spec: []any{
			entry(map[string]any{keyKind: "ticket", keyURI: "https://linear.app/chainloop/issue/PFM-7289"}),
			entry(map[string]any{keyKind: "document", keyURI: "https://linear.app/chainloop/document/x"}),
		}},
		// Kinds are open for the same reason modes are: one a newer CLI emits
		// must not be rejected by a control plane that predates it.
		{name: "a kind this schema version predates", spec: []any{entry(map[string]any{keyKind: "design"})}},
		{name: "an entry with a role, a title and a description", spec: []any{
			entry(map[string]any{keyKind: "ticket", keyRole: "task", "title": "PFM-7289: Capture the spec", "description": "The ticket that the session implements."}),
		}},
		// Roles are open for the same reason kinds are.
		{name: "a role this schema version predates", spec: []any{entry(map[string]any{keyRole: "rationale"})}},
	}

	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			payload["spec"] = tc.spec
			require.NoError(t, schemavalidators.ValidateAICodingSession(payload, ""))
		})
	}

	rejected := []struct {
		name string
		spec any
	}{
		{name: "an entry with no digest", spec: []any{entry(map[string]any{keyDigest: nil})}},
		{name: "a digest without its algorithm", spec: []any{entry(map[string]any{keyDigest: strings.TrimPrefix(digest, "sha256:")})}},
		{name: "a digest of the wrong length", spec: []any{entry(map[string]any{keyDigest: "sha256:3f78"})}},
		// The text lives in its own material. Inline content in the session
		// document is what this field replaced, and must not creep back.
		{name: "inline content", spec: []any{entry(map[string]any{"content": "ship it"})}},
		{name: "an entry with no kind", spec: []any{entry(map[string]any{keyKind: nil})}},
		{name: "an entry with no captured_at", spec: []any{entry(map[string]any{"captured_at": nil})}},
		{name: "a non-string kind", spec: []any{entry(map[string]any{keyKind: 3})}},
		{name: "a non-string role", spec: []any{entry(map[string]any{keyRole: 3})}},
		{name: "a non-string title", spec: []any{entry(map[string]any{"title": []any{"a"}})}},
		{name: "a non-string description", spec: []any{entry(map[string]any{"description": true})}},
		// The stored file is the whole file, so nothing is ever cut.
		{name: "a truncated flag", spec: []any{entry(map[string]any{"truncated": true})}},
		{name: "an unknown sibling within an entry", spec: []any{entry(map[string]any{"source": "linear"})}},
		{name: "a spec that is not a list", spec: entry(nil)},
		{name: "an entry that is not an object", spec: []any{"just the text"}},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			payload["spec"] = tc.spec
			require.Error(t, schemavalidators.ValidateAICodingSession(payload, ""))
		})
	}
}

// TestValidateAICodingSessionLineRanges covers code_changes.files[].line_ranges.
// A range can say if its lines are AI or human (spec issue-3639, line ranges
// D-005). A range with no attribution keeps its earlier meaning, so the
// property is optional.
func TestValidateAICodingSessionLineRanges(t *testing.T) {
	withRange := func(t *testing.T, r map[string]any) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_coding_session_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		payload["code_changes"] = map[string]any{
			"files": []any{
				map[string]any{"path": "main.go", "status": "modified", "line_ranges": []any{r}},
			},
		}
		return payload
	}

	const (
		keyStart       = "start"
		keyEnd         = "end"
		keyAttribution = "attribution"
	)

	testCases := []struct {
		name    string
		r       map[string]any
		wantErr bool
	}{
		{name: "accepts a range with no attribution", r: map[string]any{keyStart: 1, keyEnd: 3}},
		{name: "accepts an AI range", r: map[string]any{keyStart: 1, keyEnd: 3, keyAttribution: "ai"}},
		{name: "accepts a human range", r: map[string]any{keyStart: 4, keyEnd: 4, keyAttribution: "human"}},
		{name: "rejects a non-string attribution", r: map[string]any{keyStart: 1, keyEnd: 3, keyAttribution: 1}, wantErr: true},
		{name: "rejects an unknown property", r: map[string]any{keyStart: 1, keyEnd: 3, "owner": "ai"}, wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := schemavalidators.ValidateAICodingSession(withRange(t, tc.r), "")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateSecurityContext(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "valid security context",
			filePath: "./testdata/ai_security_context_valid.json",
		},
		{
			name:     "valid un-adjudicated (triage-only) context",
			filePath: "./testdata/ai_security_context_triage_only.json",
		},
		{
			name:     "missing required fields",
			filePath: "./testdata/ai_security_context_missing_required.json",
			wantErr:  "missing properties",
		},
		{
			name:     "completely wrong format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v any
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateSecurityContext(v, "")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

// TestValidateSecurityContextTriageFields covers the optional fields the
// triage/adjudicate split consolidated into the security context in place at
// security-context-0.1: the top-level survivors queue and discard record, and
// the scan_stats counters (adjudicated_commits, survivors_total,
// pending_survivors, triage_budget_hit, triage_input_tokens,
// triage_output_tokens, adjudication_complete). An un-adjudicated (triage-only)
// context carries survivors, discards and the triage counters, a
// fully-adjudicated context carries the adjudication frontier, a combined-scan
// context omits them all, and a genuinely unknown field is still rejected — so
// both the context object and scan_stats keep their additionalProperties: false
// contract.
func TestValidateSecurityContextTriageFields(t *testing.T) {
	load := func(t *testing.T) (map[string]any, map[string]any) {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_security_context_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))

		scan, ok := payload["scan"].(map[string]any)
		require.True(t, ok, "the fixture must carry a scan object")
		return payload, scan
	}

	t.Run("an un-adjudicated context with survivors and triage counters validates", func(t *testing.T) {
		payload, scan := load(t)
		payload["survivors"] = []any{
			map[string]any{
				"commit_sha":  "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
				"parent_sha":  "c8533df53b0af4b731cb1036ec61aee10e35c67b",
				"commit_date": "2026-08-19T19:58:28-03:00",
				"subject":     "Avoid shell invocation in command handler",
				"patch_id":    "32d18a48dac298fa43bd3dcffdb3bbfe06a008aa",
				"diff_bytes":  451,
				"attempts":    0,
			},
		}
		payload["discarded"] = []any{
			"1b8f5aa595c0953995c40e92b1669282ba76dd08",
			"c8533df53b0af4b731cb1036ec61aee10e35c67b",
		}
		scan["survivors_total"] = 1
		scan["pending_survivors"] = 1
		// Budget-stopped rather than window-exhausted: known-untriaged history sits
		// immediately behind scan.window.from_sha.
		scan["triage_budget_hit"] = true
		scan["triage_input_tokens"] = 8883
		scan["triage_output_tokens"] = 83
		scan["adjudication_complete"] = false
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("an adjudicate-produced context validates", func(t *testing.T) {
		payload, scan := load(t)
		scan["adjudicated_commits"] = []any{"8c948c742bdfc09c4aae6b3c386faeb98f925ff2"}
		scan["survivors_total"] = 1
		// The drained queue: the producer emits the zero rather than omitting it, so
		// "nothing pending" is stated rather than inferred from an absent field.
		scan["pending_survivors"] = 0
		scan["adjudication_complete"] = true
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a discard list of short SHAs is rejected", func(t *testing.T) {
		payload, _ := load(t)
		payload["discarded"] = []any{"1b8f5aa"}
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "pattern")
	})

	t.Run("a negative pending_survivors is rejected", func(t *testing.T) {
		payload, scan := load(t)
		scan["pending_survivors"] = -1
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "minimum")
	})

	t.Run("a combined-scan context validates without them", func(t *testing.T) {
		payload, _ := load(t)
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a context carrying the scan start date and in-range total validates", func(t *testing.T) {
		payload, scan := load(t)
		// PFM-8172: the attested floor the backfill mined to, and the in-range
		// denominator for coverage within that floor (distinct from repo_commits_total).
		scan["repo_commits_total"] = 8000
		scan["scan_start_date"] = "2026-05-01T00:00:00Z"
		scan["in_range_commits_total"] = 1200
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a negative in_range_commits_total is rejected", func(t *testing.T) {
		payload, scan := load(t)
		scan["in_range_commits_total"] = -1
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "minimum")
	})

	t.Run("a survivor missing its required commit_sha is rejected", func(t *testing.T) {
		payload, _ := load(t)
		payload["survivors"] = []any{map[string]any{"subject": "no sha"}}
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "missing properties")
	})

	t.Run("an unknown survivor field is rejected", func(t *testing.T) {
		payload, _ := load(t)
		payload["survivors"] = []any{map[string]any{
			"commit_sha":     "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"unexpected_key": "x",
		}}
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "additionalProperties")
	})

	t.Run("an unknown scan_stats field is still rejected", func(t *testing.T) {
		payload, scan := load(t)
		scan["unexpected_field"] = "x"
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "additionalProperties")
	})

	t.Run("an unresolved entry carrying a retryable flag validates", func(t *testing.T) {
		payload, scan := load(t)
		scan["unresolved"] = []any{map[string]any{
			"sha":       "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"reason":    "adjudication: agent error",
			"retryable": true,
		}}
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("an unresolved entry carrying a triage attempts count", func(t *testing.T) {
		testCases := []struct {
			name     string
			attempts any
			wantErr  string
		}{
			{name: "zero attempts validates", attempts: 0},
			{name: "positive attempts validates", attempts: 2},
			{name: "negative attempts is rejected", attempts: -1, wantErr: "minimum"},
			{name: "fractional attempts is rejected", attempts: 1.5, wantErr: "integer"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				payload, scan := load(t)
				scan["unresolved"] = []any{map[string]any{
					"sha":       "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
					"reason":    "triage: provider error",
					"retryable": true,
					"attempts":  tc.attempts,
				}}

				err := schemavalidators.ValidateSecurityContext(payload, "")
				if tc.wantErr != "" {
					require.ErrorContains(t, err, tc.wantErr)
					return
				}
				require.NoError(t, err)
			})
		}
	})

	t.Run("an unknown unresolved field is still rejected", func(t *testing.T) {
		payload, scan := load(t)
		scan["unresolved"] = []any{map[string]any{
			"sha":            "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"reason":         "x",
			"unexpected_key": "y",
		}}
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "additionalProperties")
	})

	t.Run("a survivor carrying an abstain verdict and reason validates", func(t *testing.T) {
		payload, _ := load(t)
		payload["survivors"] = []any{map[string]any{
			"commit_sha":     "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"verdict":        "abstain",
			"verdict_reason": "insufficient context to decide reachability",
		}}
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a no_finding verdict without a reason validates", func(t *testing.T) {
		payload, _ := load(t)
		payload["survivors"] = []any{map[string]any{
			"commit_sha": "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"verdict":    "no_finding",
		}}
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a verdict outside the enum is rejected", func(t *testing.T) {
		payload, _ := load(t)
		payload["survivors"] = []any{map[string]any{
			"commit_sha": "8c948c742bdfc09c4aae6b3c386faeb98f925ff2",
			"verdict":    "finding",
		}}
		require.ErrorContains(t, schemavalidators.ValidateSecurityContext(payload, ""), "enum")
	})
}

// TestValidateSecurityContextTraceDiscover covers the optional
// provenance.trace_discover object: the counters are required when the lookup
// ran and forbidden otherwise, and an artifact without the object stays valid.
func TestValidateSecurityContextTraceDiscover(t *testing.T) {
	const status = "status"
	onlyStatus := func(s string) map[string]any {
		return map[string]any{status: s}
	}
	ran := func(commits, matched, notFound, denied, failed int) map[string]any {
		return map[string]any{
			status:      "ran",
			"commits":   commits,
			"matched":   matched,
			"not_found": notFound,
			"denied":    denied,
			"failed":    failed,
		}
	}
	// with and without vary a lookup where every call was denied.
	with := func(key string, value any) map[string]any {
		td := ran(88, 0, 0, 88, 0)
		td[key] = value
		return td
	}
	without := func(keys ...string) map[string]any {
		td := ran(88, 0, 0, 88, 0)
		for _, k := range keys {
			delete(td, k)
		}
		return td
	}

	testCases := []struct {
		name          string
		traceDiscover map[string]any // nil leaves the field out
		wantErr       string
	}{
		{name: "absent, as in older artifacts"},
		{name: "ran with every call denied", traceDiscover: ran(88, 0, 0, 88, 0)},
		{name: "ran with matches", traceDiscover: ran(12, 3, 9, 0, 0)},
		{name: "disabled without counters", traceDiscover: onlyStatus("disabled")},
		{name: "cli_not_found without counters", traceDiscover: onlyStatus("cli_not_found")},
		{name: "missing status", traceDiscover: without(status), wantErr: "missing properties"},
		{name: "unknown property", traceDiscover: with("session_ids", []any{"x"}), wantErr: "additionalProperties"},
		{name: "unknown status", traceDiscover: onlyStatus("skipped"), wantErr: "enum"},
		{name: "negative counter", traceDiscover: with("denied", -1), wantErr: "minimum"},
		{name: "ran without counters", traceDiscover: onlyStatus("ran"), wantErr: "missing properties"},
		{name: "ran with some counters", traceDiscover: without("not_found", "failed"), wantErr: "missing properties"},
		{name: "disabled with counters", traceDiscover: with(status, "disabled"), wantErr: "not failed"},
		{name: "cli_not_found with counters", traceDiscover: with(status, "cli_not_found"), wantErr: "not failed"},
		{name: "counter as a string", traceDiscover: with("commits", "3"), wantErr: "expected integer"},
		{name: "counter as a non-integer number", traceDiscover: with("matched", 1.5), wantErr: "expected integer"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			payload, ok := loadJSONFile(t, "./testdata/ai_security_context_valid.json").(map[string]any)
			require.True(t, ok, "the fixture must be a JSON object")

			provenance, ok := payload["provenance"].(map[string]any)
			require.True(t, ok, "the fixture must carry a provenance object")
			if tc.traceDiscover != nil {
				provenance["trace_discover"] = tc.traceDiscover
			}

			err := schemavalidators.ValidateSecurityContext(payload, "")
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestValidateOpenAPI(t *testing.T) {
	testCases := []struct {
		name    string
		data    any
		wantErr string
	}{
		{
			name:    "invalid data type",
			data:    "not a map",
			wantErr: "expected object, but got string",
		},
		{
			name: "missing required fields",
			data: map[string]any{
				"openapi": "3.0.3",
			},
			wantErr: "missing properties",
		},
		{
			name: "valid Swagger 2.0 spec",
			data: loadJSONFile(t, "./testdata/swagger-2.0.json"),
		},
		{
			name: "valid OpenAPI 3.0 spec",
			data: loadJSONFile(t, "./testdata/openapi-3.0.json"),
		},
		{
			name: "valid OpenAPI 3.2 spec",
			data: loadJSONFile(t, "./testdata/openapi-3.2.json"),
		},
		{
			name: "missing required fields for Swagger 2.0",
			data: map[string]any{
				"swagger": "2.0",
			},
			wantErr: "missing properties",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := schemavalidators.ValidateOpenAPI(tc.data)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidateAsyncAPI(t *testing.T) {
	testCases := []struct {
		name    string
		data    any
		wantErr string
	}{
		{
			name:    "invalid data type",
			data:    "not a map",
			wantErr: "expected object, but got string",
		},
		{
			name: "missing required fields",
			data: map[string]any{
				"asyncapi": "2.6.0",
			},
			wantErr: "missing properties",
		},
		{
			name: "valid AsyncAPI 2.6 spec",
			data: loadJSONFile(t, "./testdata/asyncapi-2.6.json"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := schemavalidators.ValidateAsyncAPI(tc.data)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func loadJSONFile(t *testing.T, path string) any {
	t.Helper()
	f, err := os.ReadFile(path)
	require.NoError(t, err)
	var v any
	require.NoError(t, json.Unmarshal(f, &v))
	return v
}

func TestValidateAIAgentConfig(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "valid full config",
			filePath: "./testdata/ai_agent_config_valid.json",
		},
		{
			name:     "valid minimal config",
			filePath: "./testdata/ai_agent_config_minimal.json",
		},
		{
			name:     "missing agent",
			filePath: "./testdata/ai_agent_config_missing_agent.json",
			wantErr:  "missing properties: 'agent'",
		},
		{
			name:     "empty config_files array",
			filePath: "./testdata/ai_agent_config_empty_config_files.json",
		},
		{
			name:     "config file missing required fields",
			filePath: "./testdata/ai_agent_config_missing_config_file_fields.json",
			wantErr:  "missing properties",
		},
		{
			name:     "additional properties not allowed",
			filePath: "./testdata/ai_agent_config_extra_fields.json",
			wantErr:  "additionalProperties 'unknown_field' not allowed",
		},
		{
			name:     "completely wrong format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v any
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateAIAgentConfig(v, "")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

func TestValidateOSSFScorecard(t *testing.T) {
	testCases := []struct {
		name     string
		filePath string
		wantErr  string
	}{
		{
			name:     "valid scorecard report",
			filePath: "./testdata/scorecard_valid.json",
		},
		{
			name:     "completely wrong format",
			filePath: "./testdata/sbom-spdx.json",
			wantErr:  "missing properties",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.ReadFile(tc.filePath)
			require.NoError(t, err)

			var v any
			require.NoError(t, json.Unmarshal(f, &v))

			err = schemavalidators.ValidateOSSFScorecard(v, "")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}

			require.NoError(t, err)
		})
	}
}

// aiSecurityContextSchemaPath is the on-disk copy of the schema embedded by the
// package. The taxonomy guard below reads it directly so it asserts against the
// exact document that ships.
const aiSecurityContextSchemaPath = "./internal_schemas/aisecuritycontext/ai-security-context-0.1.schema.json"

// l0TaxonomyDefinitions is the slice of the AI security context schema that
// carries the L0 taxonomy: the enum that defines it and the pattern derived from
// it. JSON Schema draft-07 cannot interpolate an enum into a pattern, so the
// pattern is generated rather than referenced, and the tests below are what stop
// the two from drifting.
type l0TaxonomyDefinitions struct {
	Definitions struct {
		L0Class struct {
			Enum []string `json:"enum"`
		} `json:"l0_class"`
		L0ClassPath struct {
			Pattern string `json:"pattern"`
		} `json:"l0_class_path"`
	} `json:"definitions"`
}

// l0ClassPathPattern derives the pattern for a slash-joined, sorted path of
// taxonomy members from the taxonomy itself. Whoever edits the enum regenerates
// the pattern with this, rather than hand-editing a second copy of the list.
func l0ClassPathPattern(taxonomy []string) string {
	alternation := strings.Join(taxonomy, "|")
	return fmt.Sprintf("^$|^(%s)(/(%s))*$", alternation, alternation)
}

func readL0Taxonomy(t *testing.T) (l0TaxonomyDefinitions, []byte) {
	t.Helper()

	raw, err := os.ReadFile(aiSecurityContextSchemaPath)
	require.NoError(t, err)

	var defs l0TaxonomyDefinitions
	require.NoError(t, json.Unmarshal(raw, &defs))
	require.NotEmpty(t, defs.Definitions.L0Class.Enum, "l0_class enum must define the taxonomy")

	return defs, raw
}

// TestAISecurityContextL0TaxonomyHasSingleSource pins the taxonomy to one place.
// A second hand-maintained copy of the class list lets the two diverge silently:
// a shared_surface carrying a newly added class would be rejected while a
// fingerprint carrying the same class passes.
func TestAISecurityContextL0TaxonomyHasSingleSource(t *testing.T) {
	defs, raw := readL0Taxonomy(t)
	taxonomy := defs.Definitions.L0Class.Enum

	want := l0ClassPathPattern(taxonomy)
	require.Equal(t, want, defs.Definitions.L0ClassPath.Pattern,
		"l0_class_path.pattern is derived from the l0_class enum; regenerate it after editing the taxonomy")

	// The derived pattern repeats the alternation twice (first segment, then the
	// slash-joined tail) and nothing else in the document may spell out the
	// taxonomy. Any other occurrence is a copy that can drift.
	alternation := strings.Join(taxonomy, "|")
	require.Equal(t, 2, strings.Count(string(raw), alternation),
		"the taxonomy must only be spelled out in l0_class_path.pattern; reference #/definitions/l0_class or #/definitions/l0_class_path instead")
}

// TestValidateSecurityContextL0Class checks that the enum and the derived pattern
// accept the same taxonomy, in both the single-token position (fingerprints) and
// the slash-joined position (shared surfaces).
func TestValidateSecurityContextL0Class(t *testing.T) {
	defs, _ := readL0Taxonomy(t)
	taxonomy := defs.Definitions.L0Class.Enum

	// loadPayload returns a fresh decode per case so mutations do not leak. The
	// validator consumes generically decoded JSON, so a map is the input form here.
	loadPayload := func(t *testing.T) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_security_context_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		return payload
	}

	setClass := func(t *testing.T, payload map[string]any, section, class string) {
		t.Helper()
		entries, ok := payload[section].([]any)
		require.True(t, ok, "%s must be a populated array in the fixture", section)
		require.NotEmpty(t, entries)

		entry, ok := entries[0].(map[string]any)
		require.True(t, ok)
		entry["class"] = class
	}

	for _, class := range taxonomy {
		t.Run("fingerprint accepts "+class, func(t *testing.T) {
			payload := loadPayload(t)
			setClass(t, payload, "fingerprints", class)
			require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
		})

		t.Run("shared surface accepts "+class, func(t *testing.T) {
			payload := loadPayload(t)
			setClass(t, payload, "shared_surfaces", class)
			require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
		})
	}

	t.Run("shared surface accepts a slash-joined cluster", func(t *testing.T) {
		require.GreaterOrEqual(t, len(taxonomy), 2)

		payload := loadPayload(t)
		setClass(t, payload, "shared_surfaces", strings.Join(taxonomy, "/"))
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("shared surface accepts an empty class", func(t *testing.T) {
		payload := loadPayload(t)
		setClass(t, payload, "shared_surfaces", "")
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	rejected := []struct {
		name    string
		section string
		class   string
	}{
		{name: "fingerprint rejects a class outside the taxonomy", section: "fingerprints", class: "race_condition"},
		{name: "shared surface rejects a class outside the taxonomy", section: "shared_surfaces", class: "race_condition"},
		{name: "shared surface rejects an unknown segment in a cluster", section: "shared_surfaces", class: taxonomy[0] + "/race_condition"},
		{name: "shared surface rejects a trailing separator", section: "shared_surfaces", class: taxonomy[0] + "/"},
	}

	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			setClass(t, payload, tc.section, tc.class)
			require.Error(t, schemavalidators.ValidateSecurityContext(payload, ""))
		})
	}
}

// TestValidateSecurityContextTraceSessions covers the trace_sessions array added
// to the fix commit (fingerprint) and to each introducing commit (commit_ref):
// the valid fixture already carries one on both, and the bounds (maxItems,
// per-item minLength/maxLength) reject a pathological or malformed trailer.
func TestValidateSecurityContextTraceSessions(t *testing.T) {
	loadPayload := func(t *testing.T) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_security_context_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		return payload
	}

	// firstFingerprint returns fingerprints[0] so a case can mutate its
	// trace_sessions (the fix commit) or its introduced_by[0] (an origin commit).
	firstFingerprint := func(t *testing.T, payload map[string]any) map[string]any {
		t.Helper()
		fps, ok := payload["fingerprints"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, fps)
		fp, ok := fps[0].(map[string]any)
		require.True(t, ok)
		return fp
	}

	firstIntroducedBy := func(t *testing.T, fp map[string]any) map[string]any {
		t.Helper()
		origins, ok := fp["introduced_by"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, origins)
		origin, ok := origins[0].(map[string]any)
		require.True(t, ok)
		return origin
	}

	t.Run("the fixture carries trace_sessions on both commit roles", func(t *testing.T) {
		payload := loadPayload(t)
		fp := firstFingerprint(t, payload)
		require.NotEmpty(t, fp["trace_sessions"], "fix commit should carry trace_sessions")
		require.NotEmpty(t, firstIntroducedBy(t, fp)["trace_sessions"], "introducing commit should carry trace_sessions")
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("fix commit accepts several session ids", func(t *testing.T) {
		payload := loadPayload(t)
		firstFingerprint(t, payload)["trace_sessions"] = []any{
			"8b012929-ba7f-4986-815c-2fbe692a9a98",
			"an-opaque-non-uuid-session-id",
		}
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	overflow := make([]any, 65)
	for i := range overflow {
		overflow[i] = fmt.Sprintf("session-%02d", i)
	}

	rejected := []struct {
		name  string
		value any
	}{
		{name: "more than maxItems session ids", value: overflow},
		{name: "an empty-string session id", value: []any{""}},
		{name: "a session id longer than maxLength", value: []any{strings.Repeat("a", 257)}},
		{name: "a non-array trace_sessions", value: "not-an-array"},
	}

	for _, tc := range rejected {
		t.Run("fix commit rejects "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			firstFingerprint(t, payload)["trace_sessions"] = tc.value
			require.Error(t, schemavalidators.ValidateSecurityContext(payload, ""))
		})

		t.Run("introducing commit rejects "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			firstIntroducedBy(t, firstFingerprint(t, payload))["trace_sessions"] = tc.value
			require.Error(t, schemavalidators.ValidateSecurityContext(payload, ""))
		})
	}
}

// TestValidateSecurityContextTraceChecked covers the optional trace_checked mark
// on a fix commit (fingerprint) and on an introducing commit (introduced_by[]).
// The producer sets it when the AI coding session lookup of the commit gave a
// definite result, so that the next scan can skip the commit (PFM-8487).
func TestValidateSecurityContextTraceChecked(t *testing.T) {
	loadPayload := func(t *testing.T) map[string]any {
		t.Helper()
		f, err := os.ReadFile("./testdata/ai_security_context_valid.json")
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(f, &payload))
		return payload
	}

	firstFingerprint := func(t *testing.T, payload map[string]any) map[string]any {
		t.Helper()
		fps, ok := payload["fingerprints"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, fps)
		fp, ok := fps[0].(map[string]any)
		require.True(t, ok)
		return fp
	}

	firstIntroducedBy := func(t *testing.T, fp map[string]any) map[string]any {
		t.Helper()
		origins, ok := fp["introduced_by"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, origins)
		origin, ok := origins[0].(map[string]any)
		require.True(t, ok)
		return origin
	}

	t.Run("the fixture carries trace_checked on both commit roles", func(t *testing.T) {
		payload := loadPayload(t)
		fp := firstFingerprint(t, payload)
		require.Equal(t, true, fp["trace_checked"], "fix commit should carry trace_checked")
		require.Equal(t, true, firstIntroducedBy(t, fp)["trace_checked"], "introducing commit should carry trace_checked")
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	t.Run("a context without trace_checked validates", func(t *testing.T) {
		payload := loadPayload(t)
		fp := firstFingerprint(t, payload)
		delete(fp, "trace_checked")
		delete(firstIntroducedBy(t, fp), "trace_checked")
		require.NoError(t, schemavalidators.ValidateSecurityContext(payload, ""))
	})

	cases := []struct {
		name    string
		value   any
		wantErr bool
	}{
		{name: "true", value: true},
		{name: "false", value: false},
		{name: "a string", value: "true", wantErr: true},
		{name: "a number", value: 1, wantErr: true},
		{name: "null", value: nil, wantErr: true},
	}

	for _, tc := range cases {
		t.Run("fix commit with "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			firstFingerprint(t, payload)["trace_checked"] = tc.value
			err := schemavalidators.ValidateSecurityContext(payload, "")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})

		t.Run("introducing commit with "+tc.name, func(t *testing.T) {
			payload := loadPayload(t)
			firstIntroducedBy(t, firstFingerprint(t, payload))["trace_checked"] = tc.value
			err := schemavalidators.ValidateSecurityContext(payload, "")
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
