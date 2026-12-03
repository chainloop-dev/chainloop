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
	"bytes"
	"testing"
	"time"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/stretchr/testify/assert"
)

func TestRenderRunTimeline(t *testing.T) {
	text.DisableColors()
	t.Cleanup(text.EnableColors)

	start := time.Date(2026, 11, 30, 10, 0, 2, 0, time.Local)
	at := func(d time.Duration) *time.Time {
		v := start.Add(d)
		return &v
	}
	started := &action.RunEvent{CreatedAt: at(0), Source: timelineSourceCLI, Key: timelineKeyAttestation, Status: "started", Attestation: &action.RunEventAttestation{
		Policies: &action.RunEventPolicyCount{Evaluated: 2, Passed: 2}}}
	material := func(d time.Duration, name, status, msg string, policies *action.RunEventPolicyCount) *action.RunEvent {
		return &action.RunEvent{CreatedAt: at(d), Source: timelineSourceCLI, Key: "chainloop.material." + name, Status: status, Message: msg,
			Material: &action.RunEventMaterial{Name: name, Policies: policies}}
	}
	custom := func(d time.Duration, key, status, msg string) *action.RunEvent {
		return &action.RunEvent{CreatedAt: at(d), Source: timelineSourceCLI, Type: timelineTypeCustom, Key: key, Status: status, Message: msg}
	}
	inStep := func(e *action.RunEvent, step string) *action.RunEvent {
		e.Material.Step = step
		return e
	}
	withProgress := func(e *action.RunEvent, current, total int64) *action.RunEvent {
		e.Progress = &action.RunEventProgress{Current: current, Total: total}
		return e
	}

	testCases := []struct {
		name     string
		events   []*action.RunEvent
		progress *action.RunProgress
		stored   *action.PolicyEvaluationStatus
		want     string
	}{
		{
			name: "run in progress, with a failed then repeated add and a missing material",
			events: []*action.RunEvent{
				started,
				material(139*time.Second, "sast-report", "succeeded", "", &action.RunEventPolicyCount{Evaluated: 2, Passed: 1, Violated: 1}),
				material(188*time.Second, "sbom", "failed", "invalid CycloneDX document: missing bomFormat", nil),
				material(243*time.Second, "sbom", "succeeded", "", &action.RunEventPolicyCount{Evaluated: 2, Passed: 2}),
				material(328*time.Second, "build-log", "succeeded", "", nil),
			},
			progress: &action.RunProgress{
				RequiredTotal: 2, RequiredProvided: 1,
				AttestationPolicies: &action.RunEventPolicyCount{Evaluated: 2, Passed: 2},
				Materials: []*action.RunProgressMaterial{
					{Name: "sbom", Requirement: action.RunMaterialRequired, Status: action.RunMaterialProvided},
					{Name: "image", Requirement: action.RunMaterialRequired, Status: action.RunMaterialMissing},
					{Name: "sast-report", Requirement: action.RunMaterialOptional, Status: action.RunMaterialProvided},
					{Name: "build-log", Requirement: action.RunMaterialNotInContract, Status: action.RunMaterialProvided},
				},
			},
			want: "Timeline (reported progress) · started 10:00:02 · running for 5m43s · 1 of 2 required provided · attestation policies: 2 passed\n" +
				"├─ 10:00:02  ✓ initialized                   policies: 2 passed\n" +
				"├─ 10:02:21  ✓ added evidence `sast-report`  optional · policies: 1 passed, 1 violated\n" +
				"├─ 10:03:10  ✓ added evidence `sbom`         required · policies: 2 passed · 1 failed attempt\n" +
				"│  ├─ 10:03:10  ✗ invalid CycloneDX document: missing bomFormat\n" +
				"│  └─ 10:04:05  ✓ succeeded\n" +
				"├─ 10:05:30  ✓ added evidence `build-log`    not in contract\n" +
				"├─           ○ missing evidence `image`      required\n" +
				"└─           ● waiting for push\n",
		},
		{
			name: "provided, then a rejected duplicate add",
			events: []*action.RunEvent{
				started,
				material(60*time.Second, "sbom", "succeeded", "", nil),
				material(120*time.Second, "sbom", "failed", "material already exists in the attestation", nil),
			},
			progress: &action.RunProgress{
				RequiredTotal: 1, RequiredProvided: 1,
				Materials: []*action.RunProgressMaterial{
					{Name: "sbom", Requirement: action.RunMaterialRequired, Status: action.RunMaterialProvided, LastError: "material already exists in the attestation", FailedAttempts: 1},
				},
			},
			want: "Timeline (reported progress) · started 10:00:02 · running for 5m43s · 1 of 1 required provided\n" +
				"├─ 10:00:02  ✓ initialized            policies: 2 passed\n" +
				"├─ 10:01:02  ✓ added evidence `sbom`  required · 1 failed attempt\n" +
				"│  ├─ 10:01:02  ✓ succeeded\n" +
				"│  └─ 10:02:02  ✗ material already exists in the attestation\n" +
				"└─           ● waiting for push\n",
		},
		{
			name: "run in progress, with custom steps",
			events: []*action.RunEvent{
				started,
				custom(60*time.Second, "sast-scan", "started", "Semgrep, ruleset p/ci"),
				material(90*time.Second, "sbom", "succeeded", "", nil),
				custom(183*time.Second, "sast-scan", "succeeded", ""),
				custom(200*time.Second, "unit-tests", "failed", "3 tests failed"),
				custom(300*time.Second, "approval", "started", ""),
			},
			progress: &action.RunProgress{
				RequiredTotal: 1, RequiredProvided: 1,
				Materials: []*action.RunProgressMaterial{
					{Name: "sbom", Requirement: action.RunMaterialRequired, Status: action.RunMaterialProvided},
				},
			},
			want: "Timeline (reported progress) · started 10:00:02 · running for 5m43s · 1 of 1 required provided\n" +
				"├─ 10:00:02  ✓ initialized            policies: 2 passed\n" +
				"├─ 10:01:02  ✓ step `sast-scan`       took 2m3s\n" +
				"│  ├─ 10:01:02  ● Semgrep, ruleset p/ci\n" +
				"│  └─ 10:03:05  ✓ succeeded\n" +
				"├─ 10:01:32  ✓ added evidence `sbom`  required\n" +
				"├─ 10:03:22  ✗ step `unit-tests`      3 tests failed\n" +
				"├─ 10:05:02  ● step `approval`        running for 43s\n" +
				"└─           ● waiting for push\n",
		},
		{
			name: "evidence in the step that adds it",
			events: []*action.RunEvent{
				started,
				custom(60*time.Second, "sast-scan", "started", "Scanning 14 changed files"),
				inStep(material(67*time.Second, "sast-report", "succeeded", "", &action.RunEventPolicyCount{Evaluated: 1, Passed: 1}), "sast-scan"),
				custom(68*time.Second, "sast-scan", "succeeded", ""),
				custom(70*time.Second, "iac-scan", "started", "Scanning 3 files"),
				inStep(material(75*time.Second, "iac-report", "succeeded", "", nil), "iac-scan"),
			},
			progress: &action.RunProgress{
				Materials: []*action.RunProgressMaterial{
					{Name: "sast-report", Requirement: action.RunMaterialNotInContract, Status: action.RunMaterialProvided},
					{Name: "iac-report", Requirement: action.RunMaterialNotInContract, Status: action.RunMaterialProvided},
				},
			},
			want: "Timeline (reported progress) · started 10:00:02 · running for 5m43s · 0 of 0 required provided\n" +
				"├─ 10:00:02  ✓ initialized       policies: 2 passed\n" +
				"├─ 10:01:02  ✓ step `sast-scan`  took 8s\n" +
				"│  ├─ 10:01:02  ● Scanning 14 changed files\n" +
				"│  ├─ 10:01:09  ✓ added evidence `sast-report`  not in contract · policies: 1 passed\n" +
				"│  └─ 10:01:10  ✓ succeeded\n" +
				"├─ 10:01:12  ● step `iac-scan`   running for 4m33s\n" +
				"│  ├─ 10:01:12  ● Scanning 3 files\n" +
				"│  └─ 10:01:17  ✓ added evidence `iac-report`  not in contract\n" +
				"└─           ● waiting for push\n",
		},
		{
			name: "evidence whose step has no custom event, and evidence retried in another step",
			events: []*action.RunEvent{
				started,
				custom(60*time.Second, "scan-a", "started", ""),
				inStep(material(61*time.Second, "report", "failed", "invalid report", nil), "scan-a"),
				custom(62*time.Second, "scan-a", "failed", ""),
				custom(70*time.Second, "scan-b", "started", ""),
				inStep(material(71*time.Second, "report", "succeeded", "", nil), "scan-b"),
				custom(72*time.Second, "scan-b", "succeeded", ""),
				inStep(material(80*time.Second, "sbom", "succeeded", "", nil), "no-such-step"),
				{CreatedAt: at(120 * time.Second), Key: timelineKeyAttestation, Status: timelineSucceeded},
			},
			stored: &action.PolicyEvaluationStatus{},
			want: "Timeline · started 10:00:02 · finished 10:02:02 (2m0s) · stored\n" +
				"├─ 10:00:02  ✓ initialized            policies: 2 passed\n" +
				"├─ 10:01:02  ✗ step `scan-a`          took 2s\n" +
				"│  ├─ 10:01:02  ● started\n" +
				"│  └─ 10:01:04  ✗ failed\n" +
				"├─ 10:01:12  ✓ step `scan-b`          took 2s\n" +
				"│  ├─ 10:01:12  ● started\n" +
				"│  ├─ 10:01:13  ✓ added evidence `report`  1 failed attempt\n" +
				"│  │  ├─ 10:01:03  ✗ invalid report\n" +
				"│  │  └─ 10:01:13  ✓ succeeded\n" +
				"│  └─ 10:01:14  ✓ succeeded\n" +
				"├─ 10:01:22  ✓ added evidence `sbom`\n" +
				"└─ 10:02:02  ✓ pushed and stored\n",
		},
		{
			// spec issue-3825 R-015: the step row shows the progress of its last event, and the
			// progress updates in a row fold into the last one
			name: "run in progress, with progress of custom steps",
			events: []*action.RunEvent{
				started,
				withProgress(custom(60*time.Second, "classify-commits", "started", "Classifying 500 commits"), 0, 500),
				withProgress(custom(70*time.Second, "classify-commits", "started", ""), 120, 500),
				withProgress(custom(80*time.Second, "classify-commits", "started", ""), 240, 500),
				withProgress(custom(90*time.Second, "single", "started", ""), 3, 10),
				withProgress(custom(100*time.Second, "analyze", "started", ""), 0, 10),
				withProgress(custom(110*time.Second, "analyze", "started", ""), 10, 10),
				custom(120*time.Second, "analyze", "succeeded", ""),
			},
			progress: &action.RunProgress{},
			want: "Timeline (reported progress) · started 10:00:02 · running for 5m43s · 0 of 0 required provided\n" +
				"├─ 10:00:02  ✓ initialized              policies: 2 passed\n" +
				"├─ 10:01:02  ● step `classify-commits`  running for 4m43s · 240/500\n" +
				"│  ├─ 10:01:02  ● Classifying 500 commits · 0/500\n" +
				"│  └─ 10:01:22  ● 240/500\n" +
				"├─ 10:01:32  ● step `single`            running for 4m13s · 3/10\n" +
				"├─ 10:01:42  ✓ step `analyze`           took 20s\n" +
				"│  ├─ 10:01:42  ● 0/10\n" +
				"│  ├─ 10:01:52  ● 10/10\n" +
				"│  └─ 10:02:02  ✓ succeeded\n" +
				"└─           ● waiting for push\n",
		},
		{
			name: "stored run, with a custom step that never ended",
			events: []*action.RunEvent{
				started,
				custom(60*time.Second, "approval", "started", "waiting for approval"),
				{CreatedAt: at(120 * time.Second), Key: timelineKeyAttestation, Status: timelineSucceeded},
			},
			stored: &action.PolicyEvaluationStatus{},
			want: "Timeline · started 10:00:02 · finished 10:02:02 (2m0s) · stored\n" +
				"├─ 10:00:02  ✓ initialized        policies: 2 passed\n" +
				"├─ 10:01:02  ● step `approval`    waiting for approval\n" +
				"└─ 10:02:02  ✓ pushed and stored\n",
		},
		{
			name: "stored run, with skipped custom steps",
			events: []*action.RunEvent{
				started,
				custom(60*time.Second, "dast-scan", "skipped", "no web target"),
				custom(70*time.Second, "unit-tests", "started", ""),
				custom(90*time.Second, "unit-tests", "skipped", "cached"),
				{CreatedAt: at(120 * time.Second), Key: timelineKeyAttestation, Status: timelineSucceeded},
			},
			stored: &action.PolicyEvaluationStatus{},
			want: "Timeline · started 10:00:02 · finished 10:02:02 (2m0s) · stored\n" +
				"├─ 10:00:02  ✓ initialized        policies: 2 passed\n" +
				"├─ 10:01:02  ↷ step `dast-scan`   no web target\n" +
				"├─ 10:01:12  ↷ step `unit-tests`  took 20s\n" +
				"│  ├─ 10:01:12  ● started\n" +
				"│  └─ 10:01:32  ↷ cached\n" +
				"└─ 10:02:02  ✓ pushed and stored\n",
		},
		{
			name: "stored run",
			events: []*action.RunEvent{
				started,
				material(451*time.Second, "vulnerability-report", "succeeded", "", nil),
				{CreatedAt: at(501 * time.Second), Key: timelineKeyAttestation, Status: timelineSucceeded, Attestation: &action.RunEventAttestation{
					AttestationDigest: "sha256:4de7a1b2c3d4e5f60718293a4b5c6d7e8f"}},
			},
			stored: &action.PolicyEvaluationStatus{Total: 3, Passed: 3},
			want: "Timeline · started 10:00:02 · finished 10:08:23 (8m21s) · stored\n" +
				"├─ 10:00:02  ✓ initialized                            policies: 2 passed\n" +
				"├─ 10:07:33  ✓ added evidence `vulnerability-report`\n" +
				"└─ 10:08:23  ✓ pushed and stored                      policies: 3 passed · sha256:4de7a1b2c3d4…\n",
		},
		{
			name: "stored run blocked by a gate",
			events: []*action.RunEvent{
				started,
				{CreatedAt: at(60 * time.Second), Key: timelineKeyAttestation, Status: "succeeded", Attestation: &action.RunEventAttestation{
					AttestationDigest: "sha256:4de7"}},
			},
			stored: &action.PolicyEvaluationStatus{Total: 3, Passed: 2, Violated: 1, Blocked: true, HasGatedViolations: true},
			want: "Timeline · started 10:00:02 · finished 10:01:02 (1m0s) · stored\n" +
				"├─ 10:00:02  ✓ initialized        policies: 2 passed\n" +
				"└─ 10:01:02  ✓ pushed and stored  policies: 2 passed, 1 violated · blocked by policy gates · sha256:4de7\n",
		},
		{
			name: "expired run",
			events: []*action.RunEvent{
				started,
				{CreatedAt: at(3600 * time.Second), Key: timelineKeyAttestation, Status: "failed", Message: "expired"},
			},
			want: "Timeline · started 10:00:02 · finished 11:00:02 (1h0m0s) · failed\n" +
				"├─ 10:00:02  ✓ initialized  policies: 2 passed\n" +
				"└─ 11:00:02  ✗ failed       expired\n",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			renderRunTimeline(&buf, tc.events, tc.progress, tc.stored, start.Add(343*time.Second))
			assert.Equal(t, tc.want, buf.String())
		})
	}
}

// A run of an older CLI has no events, or only the closing event of the control plane. It
// shows as before, with no timeline.
func TestRenderRunTimelineNoCLIEvents(t *testing.T) {
	now := time.Now()
	closing := &action.RunEvent{CreatedAt: &now, Source: "control_plane", Key: timelineKeyAttestation, Status: "succeeded",
		Attestation: &action.RunEventAttestation{AttestationDigest: "sha256:4de7"}}

	for _, events := range [][]*action.RunEvent{nil, {closing}} {
		var buf bytes.Buffer
		renderRunTimeline(&buf, events, nil, nil, now)
		assert.Empty(t, buf.String())
	}
}
