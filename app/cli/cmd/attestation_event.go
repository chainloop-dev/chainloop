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
	"strings"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	pb "github.com/chainloop-dev/chainloop/app/controlplane/api/controlplane/v1"
	"github.com/spf13/cobra"
)

func newAttestationEventCmd() *cobra.Command {
	var (
		step, status, message string
		current, total        int64
	)

	cmd := &cobra.Command{
		Use:   "event",
		Short: "record a custom step of the pipeline in the progress of the attestation",
		Long: `Record a custom step of the pipeline, for example a security scan, in the timeline of the attestation in progress.
The step shows in "chainloop workflow run describe" while the attestation is in progress, and as history after the push.

Events are progress information only. They are not part of the signed attestation.
The step uses letters, digits, "_" and "-", up to 64 characters. Events with the same step are one step of the timeline.
To show a material in the step that adds it, use the same step in "chainloop attestation add --step".
A long step can report its progress with --current and --total, for example 240 of 500 commits, in repeated started events.
If the event cannot be recorded, the command fails like the other attestation commands. Use --graceful-exit to exit with success instead.`,
		Example: `  # Record the start and the end of a step
  chainloop attestation event --step sast-scan --status started --message "Semgrep, ruleset p/ci"
  chainloop attestation add --name sast-report --value report.sarif --step sast-scan
  chainloop attestation event --step sast-scan --status succeeded

  # Report the progress of a long step with repeated started events
  chainloop attestation event --step classify-commits --status started --current 0 --total 500
  chainloop attestation event --step classify-commits --status started --current 240 --total 500

  # Record a step that did not run
  chainloop attestation event --step dast-scan --status skipped --message "no web target"`,
		Args: cobra.NoArgs,
		Annotations: map[string]string{
			useAPIToken:                     trueString,
			supportsFederatedAuthAnnotation: trueString,
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			// the values are checked here and not in PreRunE: cobra checks the
			// required flags after PreRunE, and a missing flag must show its own error
			if err := action.ValidateRunEventStep(step); err != nil {
				return err
			}

			st, err := action.ParseRunEventStatus(status)
			if err != nil {
				return err
			}

			// cobra already requires --current and --total together
			var progress *pb.WorkflowRunEvent_Progress
			if cmd.Flags().Changed("current") {
				progress = &pb.WorkflowRunEvent_Progress{Current: current, Total: total}
				if err := action.ValidateRunEventProgress(progress); err != nil {
					return err
				}
			}

			a := action.NewAttestationEvent(&action.AttestationEventOpts{ActionsOpts: ActionOpts, LocalStatePath: attestationLocalStatePath})
			recorded, err := a.Run(cmd.Context(), attestationID, step, st, message, progress)
			if err != nil {
				// as in the other attestation commands, --graceful-exit turns the failure into exit 0
				return newGracefulError(err)
			}

			if !recorded {
				logger.Info().Msg("dry run, the event was not recorded")
				return nil
			}

			logger.Info().Msg("event recorded")
			return nil
		},
	}

	cmd.Flags().StringVar(&step, "step", "", "key of the step (required), with letters, digits, _ and -, up to 64 characters")
	cmd.Flags().StringVar(&status, "status", "", fmt.Sprintf("status of the step (required), valid options are %s", strings.Join(action.RunEventStatuses, ", ")))
	cmd.Flags().StringVar(&message, "message", "", "message of the event, up to 1 KB")
	cmd.Flags().Int64Var(&current, "current", 0, "progress of the step: the work done so far, from 0 to --total. Requires --total")
	cmd.Flags().Int64Var(&total, "total", 0, "progress of the step: the total work, more than 0. Requires --current")
	cobra.CheckErr(cmd.MarkFlagRequired("step"))
	cobra.CheckErr(cmd.MarkFlagRequired("status"))
	cmd.MarkFlagsRequiredTogether("current", "total")
	flagAttestationID(cmd)

	return cmd
}
