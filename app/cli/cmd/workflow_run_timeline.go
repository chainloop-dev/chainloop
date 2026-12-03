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
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	"github.com/jedib0t/go-pretty/v6/text"
)

const (
	timelineKeyAttestation = "chainloop.attestation"
	// timelineMaxDetail keeps each line of the tree readable. JSON output has the full text.
	timelineMaxDetail = 120

	timelineFailed     = action.RunEventStatusFailed
	timelineSourceCLI  = "cli"
	timelineStarted    = action.RunEventStatusStarted
	timelineSucceeded  = action.RunEventStatusSucceeded
	timelineTypeCustom = action.RunEventTypeCustom
)

// timelineNode is one line of the timeline tree
type timelineNode struct {
	at       string
	symbol   string
	name     string
	details  []string
	children []*timelineNode
}

// renderRunTimeline writes the events of a run as a tree. The root line is the attestation,
// with its start and its end. Each step is one line, and a step with more than one event
// folds its events below it. For a run in progress, progress adds the contract materials
// that are still missing, and the push that is still to come. The closing event of the
// control plane is the last line, with the policy status of the stored attestation.
func renderRunTimeline(w io.Writer, events []*action.RunEvent, progress *action.RunProgress, stored *action.PolicyEvaluationStatus, now time.Time) {
	// An older CLI records no events, and the run shows as before. The closing event of the
	// control plane alone is not a timeline.
	if !slices.ContainsFunc(events, func(e *action.RunEvent) bool { return e.Source == timelineSourceCLI }) {
		return
	}

	// group the events by key, in the order of their first event
	var keys []string
	groups := make(map[string][]*action.RunEvent)
	for _, e := range events {
		if _, ok := groups[e.Key]; !ok {
			keys = append(keys, e.Key)
		}
		groups[e.Key] = append(groups[e.Key], e)
	}

	materials := make(map[string]*action.RunProgressMaterial)
	if progress != nil {
		for _, m := range progress.Materials {
			materials[m.Name] = m
		}
	}

	// A material whose event names a custom step shows in that step (spec issue-3878 R-002).
	// The steps can come first, so the lines of those materials are built before them.
	custom := make(map[string]bool)
	for _, key := range keys {
		custom[key] = groups[key][len(groups[key])-1].Type == timelineTypeCustom
	}
	nested := make(map[string][]timedNode)
	inStep := make(map[string]bool)
	for _, key := range keys {
		evs := groups[key]
		shown := timelineShownEvent(evs)
		if shown.Material == nil || !custom[shown.Material.Step] {
			continue
		}
		inStep[key] = true
		// the line is the event that names the step, so it shows and sorts at the time of
		// that event, not of an earlier attempt that can be before the step started
		node := timelineStep(key, evs, shown, materials)
		node.at = timelineTime(shown.CreatedAt)
		nested[shown.Material.Step] = append(nested[shown.Material.Step], timedNode{at: shown.CreatedAt, node: node})
	}

	var nodes []*timelineNode
	var started, closing *action.RunEvent
	reported := make(map[string]bool)
	for _, key := range keys {
		evs := groups[key]
		switch {
		case key == timelineKeyAttestation:
			for _, e := range evs {
				if e.Status == timelineStarted {
					started = e
					nodes = append(nodes, timelineInit(e))
					break
				}
			}
			// the closing event of the control plane ends the timeline
			if last := evs[len(evs)-1]; last.Status != timelineStarted {
				closing = last
			}
		case custom[key]:
			// only a run in progress has progress, so only its open steps still run
			nodes = append(nodes, timelineCustomStep(key, evs, nested[key], progress != nil, now))
		default:
			if m := evs[len(evs)-1].Material; m != nil {
				reported[m.Name] = true
			}
			if !inStep[key] {
				nodes = append(nodes, timelineStep(key, evs, timelineShownEvent(evs), materials))
			}
		}
	}

	if progress != nil {
		for _, m := range progress.Materials {
			if m.Requirement != action.RunMaterialNotInContract && !reported[m.Name] {
				nodes = append(nodes, &timelineNode{
					symbol: text.Faint.Sprint("○"), name: "missing evidence " + timelineQuote(m.Name),
					details: []string{timelineRequirement(m)},
				})
			}
		}
		if closing == nil {
			nodes = append(nodes, &timelineNode{symbol: timelineSymbol(timelineStarted), name: "waiting for push"})
		}
	}

	if closing != nil {
		nodes = append(nodes, timelineEnd(closing, stored))
	}

	fmt.Fprintln(w, timelineHeader(started, events, closing, progress, now))
	writeTimelineNodes(w, nodes, "", timelineNameWidth(nodes))
}

// timelineHeader is the root line: the start of the attestation, and its end or how long it runs
func timelineHeader(started *action.RunEvent, events []*action.RunEvent, closing *action.RunEvent, progress *action.RunProgress, now time.Time) string {
	title := "Timeline"
	if progress != nil {
		title = "Timeline (reported progress)"
	}

	start := events[0].CreatedAt
	if started != nil {
		start = started.CreatedAt
	}

	parts := []string{title}
	if start != nil {
		parts = append(parts, "started "+timelineTime(start))
	}

	switch {
	case closing != nil:
		end := "finished " + timelineTime(closing.CreatedAt)
		if start != nil && closing.CreatedAt != nil {
			end += fmt.Sprintf(" (%s)", timelineDuration(*start, *closing.CreatedAt))
		}
		parts = append(parts, end, timelineStatus(closing.Status))
	case start != nil:
		parts = append(parts, "running for "+timelineDuration(*start, now))
	}

	if progress != nil {
		parts = append(parts, fmt.Sprintf("%d of %d required provided", progress.RequiredProvided, progress.RequiredTotal))
		if s := runPolicyCountSummary(progress.AttestationPolicies); s != "" {
			parts = append(parts, "attestation policies: "+s)
		}
	}

	return strings.Join(parts, " · ")
}

// timelineInit is the line of the start of the attestation, with the result of its
// attestation policies. The run table shows the contract and the runner.
func timelineInit(e *action.RunEvent) *timelineNode {
	node := &timelineNode{at: timelineTime(e.CreatedAt), symbol: timelineSymbol(timelineSucceeded), name: "initialized"}
	if a := e.Attestation; a != nil {
		if s := runPolicyCountSummary(a.Policies); s != "" {
			node.details = append(node.details, "policies: "+s)
		}
	}

	return node
}

// timelineEnd is the last line of the timeline. The control plane closes the timeline when
// it stores the attestation: the push and the store are one step for the user, with the
// policy status of the signed attestation and its digest. A run that ends with no store
// (reset or expiry) shows how it ended.
func timelineEnd(closing *action.RunEvent, stored *action.PolicyEvaluationStatus) *timelineNode {
	node := &timelineNode{at: timelineTime(closing.CreatedAt), symbol: timelineSymbol(closing.Status), name: closing.Status}
	if closing.Status == timelineSucceeded {
		node.name = "pushed and stored"
		node.details = append(node.details, timelinePolicyStatus(stored)...)
	}
	if d := timelineDigest(closing); d != "" {
		node.details = append(node.details, d)
	}
	if closing.Message != "" {
		node.details = append(node.details, timelineMessage(closing))
	}

	return node
}

// timelinePolicyStatus is the policy result of the stored attestation. A blocked attestation
// is stored too, and the push command fails after the store. The line does not name the
// gates: when the policy evaluations are in the CAS, the stored attestation holds only
// the counts and the blocked flag, and the push output of the CI job names them.
func timelinePolicyStatus(st *action.PolicyEvaluationStatus) []string {
	if st == nil {
		return nil
	}

	var details []string
	counts := &action.RunEventPolicyCount{Evaluated: int32(st.Total), Passed: int32(st.Passed), Violated: int32(st.Violated), Skipped: int32(st.Skipped)}
	if s := runPolicyCountSummary(counts); s != "" {
		details = append(details, "policies: "+s)
	}
	if st.Blocked {
		details = append(details, text.FgHiRed.Sprint("blocked by policy gates"))
	}

	return details
}

// timelineDigest is the short digest of the stored attestation. The attestation table has it in full.
func timelineDigest(e *action.RunEvent) string {
	if e.Attestation == nil || e.Attestation.AttestationDigest == "" {
		return ""
	}

	d := e.Attestation.AttestationDigest
	if algo, hex, ok := strings.Cut(d, ":"); ok && len(hex) > 12 {
		return algo + ":" + hex[:12] + "…"
	}
	return d
}

// timelineShownEvent is the event that the line of a material shows. A failed add after a
// successful one leaves the material in the attestation, so it is the last successful add,
// else the last event. The control plane applies the same rule to the progress
// (biz.BuildWorkflowRunProgress). The timeline needs its own copy because a finished run
// has no progress.
func timelineShownEvent(evs []*action.RunEvent) *action.RunEvent {
	for _, e := range slices.Backward(evs) {
		if e.Status == timelineSucceeded {
			return e
		}
	}

	return evs[len(evs)-1]
}

// timedNode is a line of the tree with the time that orders it among the events of a step
type timedNode struct {
	at   *time.Time
	node *timelineNode
}

// timelineStep is the line of one step of evidence. A step with more than one event folds
// its events below it.
// It shows the shown event of the step (timelineShownEvent), and the failed attempts below it.
func timelineStep(key string, evs []*action.RunEvent, shown *action.RunEvent, materials map[string]*action.RunProgressMaterial) *timelineNode {
	name := action.RunStepName(key)
	node := &timelineNode{at: timelineTime(evs[0].CreatedAt), symbol: timelineSymbol(shown.Status), name: timelineEvidenceAction(shown, name)}

	// details in order: type, value, requirement, policies
	m := shown.Material
	if m != nil && m.MaterialType != "" {
		node.details = append(node.details, m.MaterialType)
	}
	if m != nil && m.Value != "" {
		node.details = append(node.details, m.Value)
	}
	if req := materials[name]; req != nil {
		node.details = append(node.details, timelineRequirement(req))
	}
	if m != nil {
		if s := runPolicyCountSummary(m.Policies); s != "" {
			node.details = append(node.details, "policies: "+s)
		}
	}

	timelineFoldEvents(node, evs)
	if len(evs) == 1 {
		return node
	}

	var failed int
	for _, e := range evs {
		if e.Status == timelineFailed {
			failed++
		}
	}
	switch {
	case failed == 1:
		node.details = append(node.details, "1 failed attempt")
	case failed > 1:
		node.details = append(node.details, fmt.Sprintf("%d failed attempts", failed))
	}

	return node
}

// timelineCustomStep is the line of a step that the pipeline recorded with
// chainloop attestation event. It shows the status of its last event and its duration.
// A step with more than one event folds its events below it. The materials that the step
// added show below it too, in time order with its events.
func timelineCustomStep(key string, evs []*action.RunEvent, materials []timedNode, inProgress bool, now time.Time) *timelineNode {
	first, last := evs[0], evs[len(evs)-1]
	node := &timelineNode{at: timelineTime(first.CreatedAt), symbol: timelineSymbol(last.Status), name: "step " + timelineQuote(key)}

	switch {
	case first.CreatedAt == nil:
	case last.Status == timelineStarted && inProgress:
		node.details = append(node.details, "running for "+timelineDuration(*first.CreatedAt, now))
	case last.Status != timelineStarted && len(evs) > 1 && last.CreatedAt != nil:
		node.details = append(node.details, "took "+timelineDuration(*first.CreatedAt, *last.CreatedAt))
	}

	if p := timelineProgress(last); p != "" {
		node.details = append(node.details, p)
	}

	evs = timelineFoldProgressUpdates(evs)
	if len(materials) == 0 {
		timelineFoldEvents(node, evs)
		return node
	}

	// each event is a line, so that the materials show between them
	lines := make([]timedNode, 0, len(evs)+len(materials))
	for _, e := range evs {
		lines = append(lines, timedNode{at: e.CreatedAt, node: timelineEventNode(e)})
	}
	lines = append(lines, materials...)
	slices.SortStableFunc(lines, func(a, b timedNode) int {
		if a.at == nil || b.at == nil {
			return 0
		}
		return a.at.Compare(*b.at)
	})
	for _, l := range lines {
		node.children = append(node.children, l.node)
	}

	return node
}

// timelineFoldEvents adds the message of a single event to the line of its step, or
// folds the events of a repeated step below it
func timelineFoldEvents(node *timelineNode, evs []*action.RunEvent) {
	if len(evs) == 1 {
		if evs[0].Message != "" {
			node.details = append(node.details, timelineMessage(evs[0]))
		}
		return
	}

	for _, e := range evs {
		node.children = append(node.children, timelineEventNode(e))
	}
}

// timelineEventNode is the line of one event of a step: its message and its progress, or its
// status when it has neither
func timelineEventNode(e *action.RunEvent) *timelineNode {
	var parts []string
	if e.Message != "" {
		parts = append(parts, timelineMessage(e))
	}
	if p := timelineProgress(e); p != "" {
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		parts = append(parts, e.Status)
	}

	return &timelineNode{at: timelineTime(e.CreatedAt), symbol: timelineSymbol(e.Status), name: strings.Join(parts, " · ")}
}

// timelineProgress is the progress of an event as "current/total", or empty
func timelineProgress(e *action.RunEvent) string {
	if e.Progress == nil {
		return ""
	}

	return fmt.Sprintf("%d/%d", e.Progress.Current, e.Progress.Total)
}

// timelineFoldProgressUpdates keeps the last of each series of progress updates of a step.
// A progress update is a started event with progress that is not the first event of the step.
// A long step sends one every few seconds, so a step can have hundreds of them.
func timelineFoldProgressUpdates(evs []*action.RunEvent) []*action.RunEvent {
	isUpdate := func(i int) bool {
		return i > 0 && evs[i].Status == timelineStarted && evs[i].Progress != nil
	}

	out := make([]*action.RunEvent, 0, len(evs))
	for i, e := range evs {
		if isUpdate(i) && i+1 < len(evs) && isUpdate(i+1) {
			continue
		}
		out = append(out, e)
	}

	return out
}

func timelineDuration(from, to time.Time) string {
	return to.Sub(from).Round(time.Second).String()
}

// timelineEvidenceAction names what happened to a piece of evidence
func timelineEvidenceAction(last *action.RunEvent, name string) string {
	quoted := timelineQuote(name)
	switch {
	case last.Status == timelineFailed:
		return "failed to add evidence " + quoted
	case last.Material != nil && last.Material.AddedByCollector:
		return "collected evidence " + quoted
	default:
		return "added evidence " + quoted
	}
}

func timelineQuote(name string) string {
	if name == "" {
		return "(no name)"
	}
	return "`" + name + "`"
}

func writeTimelineNodes(w io.Writer, nodes []*timelineNode, prefix string, nameWidth int) {
	for i, n := range nodes {
		connector, next := "├─ ", "│  "
		if i == len(nodes)-1 {
			connector, next = "└─ ", "   "
		}

		line := fmt.Sprintf("%-8s  %s %s", n.at, n.symbol, n.name)
		if len(n.details) > 0 {
			line = fmt.Sprintf("%-8s  %s %-*s  %s", n.at, n.symbol, nameWidth, n.name, strings.Join(n.details, " · "))
		}
		fmt.Fprintln(w, strings.TrimRight(prefix+connector+line, " "))

		// the events of a step do not align with the names of the steps
		writeTimelineNodes(w, n.children, prefix+next, 0)
	}
}

func timelineNameWidth(nodes []*timelineNode) int {
	var width int
	for _, n := range nodes {
		width = max(width, utf8.RuneCountInString(n.name))
	}
	return width
}

// timelineRequirement shows how the contract asks for a material
func timelineRequirement(m *action.RunProgressMaterial) string {
	switch m.Requirement {
	case action.RunMaterialNotInContract:
		return "not in contract"
	case action.RunMaterialOneOfGroup:
		return "one of " + m.Group
	case action.RunMaterialRequired:
		return "required"
	default:
		return "optional"
	}
}

func timelineSymbol(status string) string {
	switch status {
	case timelineSucceeded:
		return text.FgHiGreen.Sprint("✓")
	case timelineFailed:
		return text.FgHiRed.Sprint("✗")
	case action.RunEventStatusCanceled:
		return text.FgYellow.Sprint("⊘")
	case action.RunEventStatusSkipped:
		return text.FgHiBlack.Sprint("↷")
	default:
		return text.FgYellow.Sprint("●")
	}
}

// timelineStatus names how the attestation ended
func timelineStatus(status string) string {
	if status == timelineSucceeded {
		return "stored"
	}
	return status
}

func timelineMessage(e *action.RunEvent) string {
	msg := e.Message
	if msg == "" {
		return e.Status
	}

	msg = strings.Join(strings.Fields(msg), " ")
	if utf8.RuneCountInString(msg) > timelineMaxDetail {
		msg = string([]rune(msg)[:timelineMaxDetail]) + "…"
	}
	if e.Status == timelineFailed {
		return text.FgHiRed.Sprint(msg)
	}
	return msg
}

func timelineTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Local().Format(time.TimeOnly)
}
