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
// that are still missing, and the push that is still to come. The closing event of the
// control plane is the last line.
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
		switch key {
		case timelineKeyAttestation:
			for _, e := range evs {
				if e.Status == "started" {
					nodes = append(nodes, timelineInit(e))
					break
				}
			}
			// the closing event of the control plane ends the timeline
			if last := evs[len(evs)-1]; last.Status != "started" {
				closing = last
			}
		default:
			if m := evs[len(evs)-1].Material; m != nil {
				reported[m.Name] = true
			}
			nodes = append(nodes, timelineStep(key, evs, materials))
		}
	}

	if progress != nil {
		for _, m := range progress.Materials {
			if m.InContract && !reported[m.Name] {
				nodes = append(nodes, &timelineNode{
					symbol: text.Faint.Sprint("○"), name: "missing evidence " + timelineQuote(m.Name),
					details: []string{timelineRequirement(m)},
				})
			}
		}
	}

	if end := timelineEnd(closing, progress != nil); end != nil {
		nodes = append(nodes, end)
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

// timelineInit is the line of the start of the attestation, with its contract and its runner
func timelineInit(e *action.RunEvent) *timelineNode {
	node := &timelineNode{at: timelineTime(e.CreatedAt), symbol: timelineSymbol("succeeded"), name: "initialized"}
	a := e.Attestation
	if a == nil {
		return node
	}

	if a.ContractName != "" {
		contract := "contract " + a.ContractName
		if a.ContractRevision > 0 {
			contract += fmt.Sprintf(" rev %d", a.ContractRevision)
		}
		node.details = append(node.details, contract)
	}
	if a.RunnerType != "" {
		node.details = append(node.details, a.RunnerType)
	}
	if a.RemoteState {
		node.details = append(node.details, "remote state")
	} else {
		node.details = append(node.details, "local state")
	}
	if s := runPolicyCountSummary(a.Policies); s != "" {
		node.details = append(node.details, "policies: "+s)
	}

	return node
}

// timelineEnd is the last line of the timeline. The control plane closes the timeline when
// it stores the attestation: the push and the store are one step for the user, with the
// policy results of the stored attestation and its digest. A run that ends with no store
// (reset or expiry) shows how it ended.
func timelineEnd(closing *action.RunEvent, inProgress bool) *timelineNode {
	switch {
	case closing == nil && inProgress:
		return &timelineNode{symbol: timelineSymbol("started"), name: "waiting for push"}
	case closing == nil:
		return nil
	}

	node := &timelineNode{at: timelineTime(closing.CreatedAt), symbol: timelineSymbol(closing.Status), name: timelineStatus(closing.Status)}
	if closing.Status == "succeeded" {
		node.name = "pushed and stored"
		if a := closing.Attestation; a != nil {
			if s := runPolicyCountSummary(a.Policies); s != "" {
				node.details = append(node.details, "policies: "+s)
			}
			// a blocked attestation is stored too, and the push command fails after it
			if len(a.BlockingPolicies) > 0 {
				node.details = append(node.details, text.FgHiRed.Sprint("blocked by: "+strings.Join(a.BlockingPolicies, ", ")))
			}
		}
	}
	if d := timelineDigest(closing); d != "" {
		node.details = append(node.details, d)
	}
	if closing.Message != "" {
		node.details = append(node.details, timelineMessage(closing))
	}

	return node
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

// timelineStep is the line of one step of evidence. A step with more than one event folds
// its events below it.
func timelineStep(key string, evs []*action.RunEvent, materials map[string]*action.RunProgressMaterial) *timelineNode {
	last := evs[len(evs)-1]
	name := action.RunStepName(key)
	node := &timelineNode{at: timelineTime(evs[0].CreatedAt), symbol: timelineSymbol(last.Status), name: timelineEvidenceAction(last, name)}

	if m := last.Material; m != nil {
		if m.MaterialType != "" {
			node.details = append(node.details, m.MaterialType)
		}
		if m.Value != "" {
			node.details = append(node.details, m.Value)
		}
	}
	if m := materials[name]; m != nil {
		node.details = append(node.details, timelineRequirement(m))
	}
	if m := last.Material; m != nil {
		if s := runPolicyCountSummary(m.Policies); s != "" {
			node.details = append(node.details, "policies: "+s)
		}
	}

	if len(evs) == 1 {
		if last.Message != "" {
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
	switch {
	case failed == 1:
		node.details = append(node.details, "1 failed attempt")
	case failed > 1:
		node.details = append(node.details, fmt.Sprintf("%d failed attempts", failed))
	}

	return node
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
