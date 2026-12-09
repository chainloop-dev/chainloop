//
// Copyright 2023-2026 The Chainloop Authors.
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
	"strconv"
	"strings"

	"github.com/chainloop-dev/chainloop/app/cli/pkg/action"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const renameOrganizationGuide = "https://docs.chainloop.dev/guides/rename-organization"

func newOrganizationUpdateCmd() *cobra.Command {
	var (
		orgName                             string
		blockOnPolicyViolation              bool
		policiesAllowedHostnames            []string
		preventImplicitWorkflowCreation     bool
		restrictContractCreation            bool
		apiTokenMaxDaysInactive             string
		enableAIAgentCollector              bool
		blockAttestationsOnReleasedVersions bool
		skipRunnerEnvVars                   bool
		envVarRedaction                     string
		redactedEnvVars                     []string
		newName                             string
	)

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update an existing organization",
		RunE: func(cmd *cobra.Command, _ []string) error {
			opts := &action.NewOrgUpdateOpts{}
			if cmd.Flags().Changed("block") {
				opts.BlockOnPolicyViolation = &blockOnPolicyViolation
			}

			if cmd.Flags().Changed("policies-allowed-hostnames") {
				opts.PoliciesAllowedHostnames = &policiesAllowedHostnames
			}

			if cmd.Flags().Changed("prevent-implicit-workflow-creation") {
				opts.PreventImplicitWorkflowCreation = &preventImplicitWorkflowCreation
			}

			if cmd.Flags().Changed("restrict-contract-creation") {
				opts.RestrictContractCreation = &restrictContractCreation
			}

			if cmd.Flags().Changed("enable-ai-agent-collector") {
				opts.EnableAIAgentCollector = &enableAIAgentCollector
			}

			if cmd.Flags().Changed("block-attestations-on-released-versions") {
				opts.BlockAttestationsOnReleasedVersions = &blockAttestationsOnReleasedVersions
			}

			if cmd.Flags().Changed("skip-runner-env-vars") {
				opts.SkipRunnerEnvVars = &skipRunnerEnvVars
			}

			if cmd.Flags().Changed("env-var-redaction") || cmd.Flags().Changed("redacted-env-var") {
				redaction, err := action.NewEnvVarRedactionPb(envVarRedaction, redactedEnvVars)
				if err != nil {
					return err
				}
				opts.EnvVarRedaction = redaction
			}

			if cmd.Flags().Changed("api-token-max-days-inactive") {
				days, err := strconv.Atoi(apiTokenMaxDaysInactive)
				if err != nil {
					return fmt.Errorf("invalid value %q: must be a number of days (0 to disable)", apiTokenMaxDaysInactive)
				}
				if days < 0 || days > 365 {
					return fmt.Errorf("api-token-max-days-inactive must be between 0 (disabled) and 365")
				}
				opts.APITokenMaxDaysInactive = &days
			}

			if cmd.Flags().Changed("new-name") {
				if newName != orgName && !flagYes {
					message := fmt.Sprintf("Rename organization %q to %q? Existing CLI automations may need new API tokens, and another organization can take the old name. See %s", orgName, newName, renameOrganizationGuide)
					if !confirmationPrompt(message) {
						return fmt.Errorf("organization rename canceled")
					}
				}
				opts.NewName = &newName
			}

			org, err := action.NewOrgUpdate(ActionOpts).Run(cmd.Context(), orgName, opts)
			if err != nil {
				return err
			}

			logger.Info().Msg("Organization updated!")

			if opts.NewName != nil && org.Name != orgName {
				logger.Info().Msgf("References to %q keep the old name, and another organization can now take it. See %s", orgName, renameOrganizationGuide)
				if err := renameSavedOrganization(viper.ConfigFileUsed(), orgName, org.Name); err != nil {
					return fmt.Errorf("organization renamed to %q, but updating the saved organization failed: %w", org.Name, err)
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&orgName, "name", "", "organization name")
	err := cmd.MarkFlagRequired("name")
	cobra.CheckErr(err)

	cmd.Flags().BoolVar(&blockOnPolicyViolation, "block", false, "set the default policy violation blocking strategy")
	cmd.Flags().StringSliceVar(&policiesAllowedHostnames, "policies-allowed-hostnames", []string{}, "set the allowed hostnames for the policy engine")
	cmd.Flags().BoolVar(&preventImplicitWorkflowCreation, "prevent-implicit-workflow-creation", false, "prevent workflows and projects from being created implicitly during attestation init")
	cmd.Flags().BoolVar(&restrictContractCreation, "restrict-contract-creation", false, "restrict contract creation (org-level and project-level) to only organization admins (owner/admin roles)")
	cmd.Flags().StringVar(&apiTokenMaxDaysInactive, "api-token-max-days-inactive", "", "maximum days of inactivity before API tokens are auto-revoked (e.g. '90', '0' to disable)")
	cmd.Flags().BoolVar(&enableAIAgentCollector, "enable-ai-agent-collector", false, "enable automatic AI agent config collection during attestation init")
	cmd.Flags().BoolVar(&blockAttestationsOnReleasedVersions, "block-attestations-on-released-versions", false, "reject new attestations pushed to project versions that are already released")
	cmd.Flags().BoolVar(&skipRunnerEnvVars, "skip-runner-env-vars", false, "opt out of storing the environment variables automatically discovered by the CI runner in the attestation")
	cmd.Flags().StringVar(&envVarRedaction, "env-var-redaction", "", fmt.Sprintf(
		"replace the values of environment variables with %s in new attestations, one of: %s, %s (variables that identify a person: %s), %s (the variables in --redacted-env-var)",
		envredaction.RedactedValue, envredaction.ModeNone, envredaction.ModeKnownIdentity,
		strings.Join(runners.KnownIdentityEnvVars(), ", "), envredaction.ModeCustom))
	cmd.Flags().StringVar(&newName, "new-name", "", "rename the organization separately from settings updates. Use --yes to skip confirmation")
	cmd.Flags().StringArrayVar(&redactedEnvVars, "redacted-env-var", nil, "exact name of an environment variable to redact, can be set multiple times. Requires --env-var-redaction custom")
	for _, setting := range []string{
		"block", "policies-allowed-hostnames", "prevent-implicit-workflow-creation",
		"restrict-contract-creation", "api-token-max-days-inactive", "enable-ai-agent-collector",
		"block-attestations-on-released-versions", "skip-runner-env-vars", "env-var-redaction", "redacted-env-var",
	} {
		cmd.MarkFlagsMutuallyExclusive("new-name", setting)
	}
	return cmd
}

// Use a separate Viper instance so flags and environment variables do not affect
// the comparison or get written to the config file.
func renameSavedOrganization(path, oldName, newName string) error {
	config := viper.New()
	config.SetConfigFile(path)
	if err := config.ReadInConfig(); err != nil {
		return err
	}
	key := confOptions.organization.viperKey
	if config.GetString(key) != oldName {
		return nil
	}

	config.Set(key, newName)
	return config.WriteConfig()
}
