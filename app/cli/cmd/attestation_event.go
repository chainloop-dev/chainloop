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
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/spf13/cobra"
)

func newAttestationEventCmd() *cobra.Command {
	var step, status, message, current, total string

	cmd := &cobra.Command{
		Use:   "event",
		Short: "record a custom step of the pipeline in the progress of the attestation",
		Long: `Record a custom step of the pipeline, for example a security scan, in the timeline of the attestation in progress.
The step shows in "chainloop workflow run describe" while the attestation is in progress, and as history after the push.

Events are progress information only. They are not part of the signed attestation.
The step uses letters, digits, "_" and "-", up to 64 characters. Events with the same step are one step of the timeline.
To show a material in the step that adds it, use the same step in "chainloop attestation add --step".
A long step can report its progress with --current and --total, for example 240 of 500 commits, in repeated started events.
If the event cannot be recorded, the command shows a warning and exits with success, so it never breaks the pipeline.`,
		Example: `  # Record the start and the end of a step
  chainloop attestation event --step sast-scan --status started --message "Semgrep, ruleset p/ci"
  chainloop attestation add --name sast-report --value report.sarif --step sast-scan
  chainloop attestation event --step sast-scan --status succeeded

  # Report the progress of a long step with repeated started events
  chainloop attestation event --step classify-commits --status started --current 0 --total 500
  chainloop attestation event --step classify-commits --status started --current 240 --total 500

  # Record a step that did not run
  chainloop attestation event --step dast-scan --status skipped --message "no web target"`,
		// the arguments are checked in RunE, so that a wrong call is a warning too
		Args: cobra.ArbitraryArgs,
		Annotations: map[string]string{
			useAPIToken:                     trueString,
			supportsFederatedAuthAnnotation: trueString,
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			// a progress signal never breaks the pipeline (spec issue-3825 R-013), so a failure to
			// record the event, and a wrong argument or flag value, is a warning and the command
			// exits with success. An unknown flag, as the removed --name, fails in cobra before
			// RunE (spec issue-3878 R-003).
			if len(args) > 0 {
				logger.Warn().Msgf("the event was not recorded: unexpected arguments %q, set the step with --step", args)
				return nil
			}
			if step == "" {
				logger.Warn().Msg("the event was not recorded: --step is required")
				return nil
			}

			st, err := action.ParseRunEventStatus(status)
			if err != nil {
				logger.Warn().Err(err).Msg("the event was not recorded")
				return nil
			}

			progress, err := parseRunEventProgress(cmd.Flags().Changed("current"), cmd.Flags().Changed("total"), current, total)
			if err != nil {
				logger.Warn().Err(err).Msg("the event was not recorded")
				return nil
			}

			a := action.NewAttestationEvent(&action.AttestationEventOpts{ActionsOpts: ActionOpts, LocalStatePath: attestationLocalStatePath})
			recorded, err := a.Run(cmd.Context(), attestationID, step, st, message, progress)
			switch {
			case err != nil:
				logger.Warn().Err(err).Msg("the event was not recorded")
			case !recorded:
				logger.Info().Msg("dry run, the event was not recorded")
			default:
				logger.Info().Msg("event recorded")
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&step, "step", "", "key of the step (required), with letters, digits, _ and -, up to 64 characters")
	cmd.Flags().StringVar(&status, "status", "", fmt.Sprintf("status of the step (required), valid options are %s", strings.Join(action.RunEventStatuses, ", ")))
	cmd.Flags().StringVar(&message, "message", "", "message of the event, up to 1 KB")
	// string flags, so that a value that is not a number is a warning and not a failure
	cmd.Flags().StringVar(&current, "current", "", "progress of the step: the work done so far, from 0 to --total. Requires --total")
	cmd.Flags().StringVar(&total, "total", "", "progress of the step: the total work, more than 0. Requires --current")
	flagAttestationID(cmd)

	return cmd
}

// parseRunEventProgress returns the progress of the flags, or nil when neither is set. A flag
// that is set with an empty value is set, so its value is wrong. The action checks the values
// with the rules of the control plane.
func parseRunEventProgress(currentSet, totalSet bool, current, total string) (*pb.WorkflowRunEvent_Progress, error) {
	if !currentSet && !totalSet {
		return nil, nil
	}
	if !currentSet || !totalSet {
		return nil, errors.New("set both --current and --total, or neither")
	}

	c, err := strconv.ParseInt(current, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid --current %q: %w", current, err)
	}
	t, err := strconv.ParseInt(total, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid --total %q: %w", total, err)
	}

	return &pb.WorkflowRunEvent_Progress{Current: c, Total: t}, nil
}
