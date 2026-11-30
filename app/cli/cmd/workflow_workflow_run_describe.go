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

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"code.cloudfoundry.org/bytefmt"
	"github.com/chainloop-dev/chainloop/app/cli/cmd/output"
	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	attv1 "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/muesli/reflow/wrap"
	"github.com/secure-systems-lab/go-securesystemslib/dsse"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

const formatStatement = "statement"
const formatAttestation = "attestation"

// outputs the payload in PAE encoding, so that it matches the signature in the attestation,
// and it's easily verifiable by external tools
const formatPayloadPAE = "payload-pae"

func newWorkflowWorkflowRunDescribeCmd() *cobra.Command {
	var (
		runID, attestationDigest, publicKey string
		certPath, chainPath                 string
		verifyAttestation                   bool
	)

	// TODO: Replace by retrieving key from rekor
	const signingKeyEnvVarName = "CHAINLOOP_SIGNING_PUBLIC_KEY"

	cmd := &cobra.Command{
		Use:   "describe",
		Short: "View a Workflow Run",
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if verifyAttestation && publicKey == "" && certPath == "" {
				return errors.New("a public key or certificate needs to be provided for verification")
			}

			if runID == "" && attestationDigest == "" {
				return errors.New("either a run ID or the attestation digest needs to be provided")
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := action.NewWorkflowRunDescribe(ActionOpts).Run(context.Background(), &action.WorkflowRunDescribeOpts{
				RunID:         runID,
				Digest:        attestationDigest,
				PublicKeyRef:  publicKey,
				CertPath:      certPath,
				CertChainPath: chainPath,
				Verify:        verifyAttestation,
			})
			if err != nil {
				return err
			}

			return encodeAttestationOutput(res, os.Stdout)
		},
	}

	cmd.Flags().StringVar(&runID, "id", "", "workflow Run ID")
	cmd.Flags().StringVarP(&attestationDigest, "digest", "d", "", "content digest of the attestation")

	cmd.Flags().BoolVar(&verifyAttestation, "verify", false, "verify the attestation")
	cmd.Flags().StringVar(&publicKey, "key", "", fmt.Sprintf("public key used to verify the attestation. Note: You can also use env variable %s", signingKeyEnvVarName))

	if publicKey == "" {
		publicKey = os.Getenv(signingKeyEnvVarName)
	}

	cmd.Flags().StringVar(&certPath, "cert", "", "public certificate in PEM format to be used to verify the attestation")
	cmd.Flags().StringVar(&chainPath, "cert-chain", "", "certificate chain (intermediates, root) in PEM format to be used to verify the attestation")

	// Override default output flag
	cmd.InheritedFlags().StringVarP(&flagOutputFormat, "output", "o", "table", "output format, valid options are table, json, attestation, statement or payload-pae")

	return cmd
}

func workflowRunDescribeTableOutput(run *action.WorkflowRunItemFull) error {
	// General info table
	wf := run.Workflow
	wr := run.WorkflowRun

	gt := output.NewTableWriter()
	gt.SetTitle("Workflow")
	gt.AppendRow(table.Row{"ID", wf.ID})
	gt.AppendRow(table.Row{"Name", wf.Name})
	gt.AppendRow(table.Row{"Team", wf.Team})
	gt.AppendRow(table.Row{"Project", wf.Project})
	gt.AppendRow(table.Row{"Version", versionString(wr.ProjectVersion)})
	gt.AppendSeparator()

	gt.AppendRow(table.Row{"Workflow Run"})
	gt.AppendSeparator()
	gt.AppendRow(table.Row{"ID", wr.ID})
	gt.AppendRow(table.Row{"Initialized At", wr.CreatedAt.Format(time.RFC822)})
	if fa := wr.FinishedAt; fa != nil {
		gt.AppendRow(table.Row{"Finished At", wr.FinishedAt.Format(time.RFC822)})
	}
	gt.AppendRow(table.Row{"State", wr.State})
	if wr.Reason != "" {
		gt.AppendRow(table.Row{"Failure Reason", wr.Reason})
	}
	gt.AppendRow(table.Row{"Policy Status", wr.PolicyStatus})
	gt.AppendRow(table.Row{"Runner Link", wr.RunURL})

	if run.Progress != nil {
		gt.AppendRow(table.Row{"Running for", time.Since(*wr.CreatedAt).Round(time.Second).String()})
		gt.Render()
		runProgressTables(run.Progress, run.Events)
		return nil
	}

	if run.WorkflowRun.FinishedAt == nil {
		gt.Render()
		runTimelineTable(run.Events, nil)
		logger.Info().Msg("the attestation crafting process is in progress, it has not been received yet")
		return nil
	}

	att := run.Attestation
	if att == nil {
		gt.Render()
		runTimelineTable(run.Events, nil)
		logger.Warn().Msg("there was an issue retrieving the attestation")
		return nil
	}

	gt.AppendSeparator()
	gt.AppendRow(table.Row{"Statement"})
	gt.AppendSeparator()
	gt.AppendRow(table.Row{"Payload Type", att.Envelope.PayloadType})
	gt.AppendRow(table.Row{"Digest", att.Digest})
	color := text.FgHiRed
	if run.Verified {
		color = text.FgHiGreen
	}
	gt.AppendRow(table.Row{"Verified", color.Sprint(run.Verified)})
	if len(att.Annotations) > 0 {
		gt.AppendRow(table.Row{"Annotations", "------"})
		for _, a := range att.Annotations {
			gt.AppendRow(table.Row{"", fmt.Sprintf("%s: %s", a.Name, a.Value)})
		}
	}

	appendPolicyStrategyRows(att.PolicyEvaluationStatus, gt)

	appendPolicySection(att, gt, flagDebug)

	if run.Attestation.AttestationViewURL != "" {
		gt.AppendRow(table.Row{"Attestation View URL", run.Attestation.AttestationViewURL})
	}

	gt.Render()

	predicateV1Table(att)
	// The timeline is history: the signed attestation above is the source of truth
	runTimelineTable(run.Events, nil)
	logger.Info().Msg("you can use the flag \"--output statement\" to see the full in-toto statement")
	return nil
}

// runProgressTables shows the reported progress of a run in progress
func runProgressTables(progress *action.RunProgress, events []*action.RunEvent) {
	mt := output.NewTableWriter()
	mt.SetTitle(fmt.Sprintf("Materials (reported progress)    %d of %d required provided", progress.RequiredProvided, progress.RequiredTotal))
	for _, m := range progress.Materials {
		requirement := "optional"
		switch {
		case !m.InContract:
			requirement = "not in contract"
		case m.Group != "":
			requirement = "one of " + m.Group
		case m.Required:
			requirement = "required"
		}

		state := text.FgHiRed.Sprint("missing")
		if m.Provided {
			state = text.FgHiGreen.Sprint("provided")
		}

		var notes []string
		if s := runPolicyCountSummary(m.Policies); s != "" {
			notes = append(notes, s)
		}
		if m.FailedAdds > 0 {
			notes = append(notes, fmt.Sprintf("(%d failed add)", m.FailedAdds))
		}
		if m.Error != "" {
			notes = append(notes, m.Error)
		}

		mt.AppendRow(table.Row{m.Name, m.Type, requirement, state, wrap.String(strings.Join(notes, " "), 80)})
	}
	mt.Render()

	if s := runPolicyCountSummary(progress.AttestationPolicies); s != "" {
		pt := output.NewTableWriter()
		pt.AppendRow(table.Row{"Policies (reported progress)", "attestation: " + s})
		pt.Render()
	}

	runTimelineTable(events, progress.Steps)
}

// runTimelineTable shows the events of a run in order. The duration of a step shows on its first event.
func runTimelineTable(events []*action.RunEvent, steps []*action.RunProgressStep) {
	if len(events) == 0 {
		return
	}

	durations := make(map[string]time.Duration, len(steps))
	for _, s := range steps {
		durations[s.Key] = s.Duration
	}

	tt := output.NewTableWriter()
	tt.SetTitle("Timeline")
	seen := make(map[string]bool)
	for _, e := range events {
		var at, duration string
		if e.CreatedAt != nil {
			at = e.CreatedAt.Local().Format(time.TimeOnly)
		}
		if !seen[e.Key] && durations[e.Key] > 0 {
			duration = durations[e.Key].Round(time.Second).String()
		}
		seen[e.Key] = true

		status := e.Status
		if status == "failed" {
			status = text.FgHiRed.Sprint(status)
		}

		tt.AppendRow(table.Row{at, action.RunStepName(e.Key), status, duration, wrap.String(e.Message, 80)})
	}
	tt.Render()
}

// runPolicyCountSummary returns for example "2 passed, 1 violated", or an empty string with no evaluations
func runPolicyCountSummary(c *action.RunEventPolicyCount) string {
	if c == nil || c.Evaluated == 0 {
		return ""
	}

	parts := make([]string, 0, 3)
	if c.Passed > 0 {
		parts = append(parts, fmt.Sprintf("%d passed", c.Passed))
	}
	if c.Violated > 0 {
		parts = append(parts, fmt.Sprintf("%d violated", c.Violated))
	}
	if c.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", c.Skipped))
	}

	return strings.Join(parts, ", ")
}

// appendPolicyStrategyRows adds the policy enforcement rows of a run.
// Only show the strategy when it is enforced. Showing "ADVISORY" is misleading
// when individual policies are configured as gates.
func appendPolicyStrategyRows(status *action.PolicyEvaluationStatus, gt table.Writer) {
	enforced := status.Strategy == action.PolicyViolationBlockingStrategyEnforced
	if enforced {
		gt.AppendRow(table.Row{"Policies violation strategy", status.Strategy})
	}
	if status.Blocked {
		gt.AppendRow(table.Row{"Run Blocked", status.Blocked})
	}
	if status.HasGatedViolations {
		gt.AppendRow(table.Row{"Run Gated", text.Colors{text.FgHiRed}.Sprint(status.HasGatedViolations)})
	}
	if enforced {
		gt.AppendRow(table.Row{"Policy enforcement bypassed", status.Bypassed})
	}
}

func predicateV1Table(att *action.WorkflowRunAttestationItem) {
	// Materials
	materials := att.Materials
	if len(materials) > 0 {
		mt := output.NewTableWriter()
		mt.SetTitle("Materials")

		for _, m := range materials {
			mt.AppendRow(table.Row{"Name", m.Name})
			mt.AppendRow(table.Row{"Type", m.Type})
			if m.Filename != "" {
				mt.AppendRow(table.Row{"Filename", m.Filename})
			}

			// We do not want to show the value if it is a file
			if !m.EmbeddedInline && m.UploadedToCAS || m.Type == "CONTAINER_IMAGE" {
				v := m.Value
				if m.Tag != "" {
					v = fmt.Sprintf("%s:%s", v, m.Tag)
				}
				if v != "" {
					mt.AppendRow(table.Row{"Value", wrap.String(v, 100)})
				}
			}

			if m.Hash != "" {
				mt.AppendRow(table.Row{"Digest", m.Hash})
			}

			if len(m.Annotations) > 0 {
				mt.AppendRow(table.Row{"Annotations", "------"})
				for _, a := range m.Annotations {
					mt.AppendRow(table.Row{"", wrap.String(fmt.Sprintf("%s: %s", a.Name, a.Value), 100)})
				}
			}
			evs := att.PolicyEvaluations[m.Name]
			if len(evs) > 0 {
				mt.AppendRow(table.Row{"Policies", "------"})
				policiesTable(evs, mt, flagDebug)
			}
			mt.AppendSeparator()
		}

		mt.Render()
	}

	envVars := att.EnvVars
	if len(envVars) > 0 {
		mt := output.NewTableWriter()
		mt.SetTitle("Environment Variables")

		header := table.Row{"Name", "Value"}
		mt.AppendHeader(header)
		for _, e := range envVars {
			mt.AppendRow(table.Row{e.Name, e.Value})
		}
		mt.Render()
	}
}

func policiesTable(evs []*action.PolicyEvaluation, mt table.Writer, debugMode bool) {
	for _, ev := range evs {
		msg := ""

		switch {
		case ev.Skipped:
			switch {
			case len(ev.SkipReasons) == 1:
				msg = text.Colors{text.FgHiYellow}.Sprintf("skipped - %s", ev.SkipReasons[0])
			case debugMode:
				msg = text.Colors{text.FgHiYellow}.Sprintf("skipped - multiple reasons:\n  - %s",
					strings.Join(ev.SkipReasons, "\n  - "))
			default:
				msg = text.Colors{text.FgHiYellow}.Sprint("the policy was skipped in all execution paths")
			}
		case len(ev.Violations) == 0:
			msg = text.Colors{text.FgHiGreen}.Sprint("Ok")
		default:
			hasActive := false
			lines := make([]string, 0, len(ev.Violations))
			for _, v := range ev.Violations {
				color := text.FgHiRed
				if v.Suppress {
					color = text.FgHiYellow
				} else {
					hasActive = true
				}
				lines = append(lines, text.Colors{color}.Sprint(violationSummary(v)))
			}
			// When every finding is suppressed the gate passed; lead with
			// "Ok" so the row carries the same signal as the no-violations
			// case rather than reading like a failure.
			switch {
			case !hasActive:
				msg = text.Colors{text.FgHiGreen}.Sprint("Ok") + "\n  - " + strings.Join(lines, "\n  - ")
			case len(lines) == 1:
				msg = lines[0]
			default:
				msg = "\n  - " + strings.Join(lines, "\n  - ")
			}
		}

		name := ev.Name
		if ev.Gate {
			name = fmt.Sprintf("%s (gate)", ev.Name)
		}
		mt.AppendRow(table.Row{"", fmt.Sprintf("%s: %s", name, msg)})
	}
}

// appendPolicySection renders the attestation-level policies, either as the
// usual per-policy rows or, when the server declined to inline the evaluations,
// as a notice explaining why. Either way it closes with the bundle in the CAS
// backend, which holds the full set of evaluations the table only summarizes.
func appendPolicySection(att *action.WorkflowRunAttestationItem, gt table.Writer, debugMode bool) {
	ref := att.PolicyEvaluationsRef

	// A missing reference means the evaluations, if any, came inline: there is
	// no bundle to point at.
	if ref == nil || ref.Inlined {
		if evs := att.PolicyEvaluations[chainloop.AttPolicyEvaluation]; len(evs) > 0 {
			gt.AppendRow(table.Row{"Policies", "------"})
			policiesTable(evs, gt, debugMode)
		}
	} else {
		gt.AppendRow(table.Row{"Policies", "------"})
		for _, line := range policyEvaluationsRefNotice(ref, att.PolicyEvaluationStatus) {
			gt.AppendRow(table.Row{"", line})
		}
	}

	appendPolicyEvaluationsBundleRow(ref, gt)
}

// appendPolicyEvaluationsBundleRow points at the policy-evaluation bundle
// whenever there is a digest to point at, including when the server could not
// read it: the caller may well have access the control plane lacked.
func appendPolicyEvaluationsBundleRow(ref *action.PolicyEvaluationsRef, gt table.Writer) {
	if ref == nil || ref.Digest == "" {
		return
	}

	gt.AppendRow(table.Row{"Policy evaluations bundle", downloadPolicyEvaluationsHint(ref)})
}

// policyEvaluationsRefNotice renders the lines shown in place of the policy
// table when the server returned a reference instead of the evaluations. It
// leads with the counters, which stay accurate no matter how large the bundle
// is.
func policyEvaluationsRefNotice(ref *action.PolicyEvaluationsRef, status *action.PolicyEvaluationStatus) []string {
	if ref == nil {
		return nil
	}

	reason := "could not be retrieved from the CAS backend"
	if ref.Reason == action.PolicyEvaluationsRefReasonTooLarge {
		reason = "too large to include inline"
		if ref.SizeBytes > 0 {
			reason = fmt.Sprintf("%s (%s)", reason, bytefmt.ByteSize(uint64(ref.SizeBytes)))
		}
	}

	// Without counters there is nothing to summarize, so name the subject instead.
	if status == nil {
		return []string{fmt.Sprintf("policy evaluations %s", reason)}
	}

	counters := fmt.Sprintf("%d evaluations, %d violations", status.Total, status.Violated)
	if status.Suppressed > 0 {
		counters = fmt.Sprintf("%s (%d suppressed)", counters, status.Suppressed)
	}

	return []string{fmt.Sprintf("%s - %s", counters, reason)}
}

func downloadPolicyEvaluationsHint(ref *action.PolicyEvaluationsRef) string {
	return fmt.Sprintf("chainloop artifact download --digest %s", ref.Digest)
}

// violationSummary builds a single-line description of a violation using the
// structured finding when present (CVE id + severity + package + location +
// fix info, or SAST rule + location, or license + component). Falls back to
// the first line of Message — vuln policies emit a multi-line markdown report there
// which would otherwise break the row layout. The resolved assessment
// status, if any, is appended inside the same severity-parens regardless
// of suppression so AFFECTED / UNDER_INVESTIGATION / etc. surface on
// active findings too.
func violationSummary(v *action.PolicyViolation) string {
	statusTag := prettyAssessmentStatus(violationAssessment(v).GetEffectiveStatus())
	if statusTag == "" && v.Suppress {
		statusTag = "suppressed"
	}

	switch {
	case v.Vulnerability != nil:
		f := v.Vulnerability
		head := f.GetExternalId()
		if tag := joinTag(f.GetSeverity(), statusTag); tag != "" {
			head = fmt.Sprintf("%s (%s)", head, tag)
		}
		if pkg := prettyPurl(f.GetPackagePurl()); pkg != "" {
			head += " " + pkg
		}
		// Only set when the policy reports per-copy findings; it is what tells
		// two findings for the same package in the same artifact apart.
		if loc := f.GetLocation(); loc != "" {
			head += " at " + loc
		}
		if fix := f.GetFixedVersion(); fix != "" {
			head += " [fix: " + fix + "]"
		}
		return head
	case v.Sast != nil:
		f := v.Sast
		out := f.GetRuleId()
		if tag := joinTag(f.GetSeverity(), statusTag); tag != "" {
			out = fmt.Sprintf("%s (%s)", out, tag)
		}
		if loc := f.GetLocation(); loc != "" {
			if ln := f.GetLineNumber(); ln > 0 {
				out = fmt.Sprintf("%s at %s:%d", out, loc, ln)
			} else {
				out = fmt.Sprintf("%s at %s", out, loc)
			}
		}
		return out
	case v.LicenseViolation != nil:
		f := v.LicenseViolation
		out := f.GetLicenseId()
		if statusTag != "" {
			out = fmt.Sprintf("%s (%s)", out, statusTag)
		}
		if c := f.GetComponentName(); c != "" {
			if ver := f.GetComponentVersion(); ver != "" {
				out = fmt.Sprintf("%s — %s@%s", out, c, ver)
			} else {
				out = fmt.Sprintf("%s — %s", out, c)
			}
		}
		return out
	}
	head := strings.SplitN(strings.TrimSpace(v.Message), "\n", 2)[0]
	if head == "" {
		head = v.Subject
	}
	if statusTag != "" {
		head = fmt.Sprintf("%s (%s)", head, statusTag)
	}
	return head
}

// joinTag combines severity and the assessment status into the
// comma-separated parenthetical shown after the finding id.
func joinTag(severity, status string) string {
	sev := strings.ToUpper(severity)
	switch {
	case sev != "" && status != "":
		return sev + ", " + status
	case sev != "":
		return sev
	default:
		return status
	}
}

// violationAssessment returns the assessment attached to whichever structured
// finding the violation carries, or nil. Centralizes the type dispatch.
func violationAssessment(v *action.PolicyViolation) *attv1.PolicyAssessmentResult {
	switch {
	case v.Vulnerability != nil:
		return v.Vulnerability.GetAssessment()
	case v.Sast != nil:
		return v.Sast.GetAssessment()
	case v.LicenseViolation != nil:
		return v.LicenseViolation.GetAssessment()
	}
	return nil
}

func prettyAssessmentStatus(s string) string {
	return strings.TrimPrefix(s, "ASSESSMENT_STATUS_")
}

// prettyPurl shortens "pkg:type/[namespace/]name@version[?qualifiers][#sub]"
// to "name@version" with percent-decoding applied — PURL requires `+` in
// version strings to be encoded as %2B, which is unreadable in CLI output.
func prettyPurl(purl string) string {
	if purl == "" {
		return ""
	}
	s := strings.TrimPrefix(purl, "pkg:")
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if decoded, err := url.PathUnescape(s); err == nil {
		s = decoded
	}
	return s
}

func encodeAttestationOutput(run *action.WorkflowRunItemFull, writer io.Writer) error {
	// Try to encode as a table or json
	err := output.EncodeOutput(flagOutputFormat, run, workflowRunDescribeTableOutput)
	// It was correctly encoded, we are done
	if err == nil {
		return nil
	}

	// It could not be encoded but for a reason that's not because it was a custom format
	if !errors.Is(err, output.ErrOutputFormatNotImplemented) {
		return err
	}

	// Try to encode the output using some additional custom formats
	if run.Attestation == nil {
		logger.Info().Msg("This run doesn't have an attestation, noop")
		return nil
	}

	switch flagOutputFormat {
	case formatStatement:
		return output.EncodeJSON(run.Attestation.Statement())
	case formatAttestation:
		if run.Attestation.Bundle != nil {
			var bundle protobundle.Bundle
			err = protojson.Unmarshal(run.Attestation.Bundle, &bundle)
			if err != nil {
				return fmt.Errorf("unmarshaling attestation: %w", err)
			}

			return output.EncodeProtoJSON(&bundle)
		}

		return output.EncodeJSON(run.Attestation.Envelope)
	case formatPayloadPAE:
		return encodePAE(run, writer)
	default:
		return output.ErrOutputFormatNotImplemented
	}
}

func encodePAE(run *action.WorkflowRunItemFull, writer io.Writer) error {
	payload, err := run.Attestation.Envelope.DecodeB64Payload()
	if err != nil {
		return fmt.Errorf("could not decode attestation payload: %w", err)
	}
	_, err = fmt.Fprint(writer, string(dsse.PAE(run.Attestation.Envelope.PayloadType, payload)))
	return err
}
