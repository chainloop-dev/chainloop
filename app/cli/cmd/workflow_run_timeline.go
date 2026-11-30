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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	"github.com/jedib0t/go-pretty/v6/text"
)

const (
	timelineKeyAttestation = "chainloop.attestation"
	timelineKeyPush        = "chainloop.push"
	// timelineMaxDetail keeps each line of the tree readable. JSON output has the full text.
	timelineMaxDetail = 120

	timelineFailed = "failed"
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
// that are still missing, and the push that is still to come.
func renderRunTimeline(w io.Writer, events []*action.RunEvent, progress *action.RunProgress, now time.Time) {
	if len(events) == 0 {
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

	var nodes []*timelineNode
	var closing *action.RunEvent
	reported := make(map[string]bool)
	for _, key := range keys {
		evs := groups[key]
		if key == timelineKeyAttestation {
			// the start is in the header, and the closing event is the last line
			if last := evs[len(evs)-1]; last.Status != "started" {
				closing = last
			}
			continue
		}

		if m := evs[len(evs)-1].Material; m != nil {
			reported[m.Name] = true
		}
		nodes = append(nodes, timelineStep(key, evs, materials))
	}

	if progress != nil {
		for _, m := range progress.Materials {
			if m.InContract && !reported[m.Name] {
				nodes = append(nodes, &timelineNode{
					symbol: text.Faint.Sprint("○"), name: m.Name,
					details: []string{timelineRequirement(m), text.FgHiRed.Sprint("missing")},
				})
			}
		}
		if _, pushed := groups[timelineKeyPush]; !pushed && closing == nil {
			nodes = append(nodes, &timelineNode{symbol: text.FgYellow.Sprint("●"), name: "waiting for push"})
		}
	}

	if closing != nil {
		nodes = append(nodes, timelineClosing(closing))
	}

	fmt.Fprintln(w, timelineHeader(groups[timelineKeyAttestation], events, closing, progress, now))
	writeTimelineNodes(w, nodes, "", timelineNameWidth(nodes))
}

// timelineHeader is the root line: the start of the attestation, and its end or how long it runs
func timelineHeader(attestation, events []*action.RunEvent, closing *action.RunEvent, progress *action.RunProgress, now time.Time) string {
	title := "Timeline"
	if progress != nil {
		title = "Timeline (reported progress)"
	}

	start := events[0].CreatedAt
	for _, e := range attestation {
		if e.Status == "started" {
			start = e.CreatedAt
			break
		}
	}

	parts := []string{title}
	if start != nil {
		parts = append(parts, "started "+timelineTime(start))
	}

	switch {
	case closing != nil:
		end := "finished " + timelineTime(closing.CreatedAt)
		if start != nil && closing.CreatedAt != nil {
			end += fmt.Sprintf(" (%s)", closing.CreatedAt.Sub(*start).Round(time.Second))
		}
		parts = append(parts, end, timelineStatus(closing.Status))
	case start != nil:
		parts = append(parts, "running for "+now.Sub(*start).Round(time.Second).String())
	}

	if progress != nil {
		parts = append(parts, fmt.Sprintf("%d of %d required provided", progress.RequiredProvided, progress.RequiredTotal))
		if s := runPolicyCountSummary(progress.AttestationPolicies); s != "" {
			parts = append(parts, "attestation policies: "+s)
		}
	}

	return strings.Join(parts, " · ")
}

// timelineStep is the line of one step. A step with more than one event folds its events below it.
func timelineStep(key string, evs []*action.RunEvent, materials map[string]*action.RunProgressMaterial) *timelineNode {
	last := evs[len(evs)-1]
	node := &timelineNode{at: timelineTime(evs[0].CreatedAt), symbol: timelineSymbol(last.Status), name: action.RunStepName(key)}

	if m := materials[node.name]; m != nil {
		node.details = append(node.details, timelineRequirement(m))
	}

	switch {
	case last.Material != nil:
		if s := runPolicyCountSummary(last.Material.Policies); s != "" {
			node.details = append(node.details, s)
		}
	case last.Push != nil:
		if s := runPolicyCountSummary(last.Push.Policies); s != "" {
			node.details = append(node.details, s)
		}
		if len(last.Push.BlockingPolicies) > 0 {
			node.details = append(node.details, text.FgHiRed.Sprint("blocked by: "+strings.Join(last.Push.BlockingPolicies, ", ")))
		}
	}

	if len(evs) == 1 {
		// the blocked push already shows its gates
		if last.Message != "" && last.Push == nil {
			node.details = append(node.details, timelineMessage(last))
		}
		return node
	}

	var failed int
	for _, e := range evs {
		if e.Status == timelineFailed {
			failed++
		}
		node.children = append(node.children, &timelineNode{at: timelineTime(e.CreatedAt), symbol: timelineSymbol(e.Status), name: timelineMessage(e)})
	}
	if failed > 0 {
		node.details = append(node.details, fmt.Sprintf("%d failed", failed))
	}

	return node
}

// timelineClosing is the last line: how the control plane closed the attestation
func timelineClosing(e *action.RunEvent) *timelineNode {
	node := &timelineNode{at: timelineTime(e.CreatedAt), symbol: timelineSymbol(e.Status), name: "attestation " + timelineStatus(e.Status)}
	if a := e.Attestation; a != nil && a.AttestationDigest != "" {
		node.details = append(node.details, a.AttestationDigest)
	}
	if e.Message != "" {
		node.details = append(node.details, timelineMessage(e))
	}
	return node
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
	switch {
	case !m.InContract:
		return "not in contract"
	case m.Group != "":
		return "one of " + m.Group
	case m.Required:
		return "required"
	default:
		return "optional"
	}
}

func timelineSymbol(status string) string {
	switch status {
	case "succeeded":
		return text.FgHiGreen.Sprint("✓")
	case timelineFailed:
		return text.FgHiRed.Sprint("✗")
	case "canceled":
		return text.FgYellow.Sprint("⊘")
	default:
		return text.FgYellow.Sprint("●")
	}
}

// timelineStatus names how the attestation ended
func timelineStatus(status string) string {
	if status == "succeeded" {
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
