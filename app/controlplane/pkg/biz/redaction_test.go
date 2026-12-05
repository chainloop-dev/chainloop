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

package biz

import (
	"testing"

	schemaapi "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	attestationapi "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/runners"
	"github.com/chainloop-dev/chainloop/pkg/attestation/envredaction"
	"github.com/chainloop-dev/chainloop/pkg/attestation/renderer/chainloop"
	intoto "github.com/in-toto/attestation/go/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	myOwnerVar   = "MY_OWNER"
	clearNameErr = "the commit author name must be redacted"
)

func TestOrganizationRedactedEnvVars(t *testing.T) {
	known := runners.KnownIdentityEnvVars()

	testCases := []struct {
		name string
		org  *Organization
		want []string
	}{
		{name: "nil organization", org: nil},
		{name: "no redaction", org: &Organization{}},
		{name: "PII redaction", org: &Organization{PIIRedaction: true}, want: known},
		{
			name: "custom list",
			org:  &Organization{EnvVarRedaction: &EnvVarRedaction{Mode: envredaction.ModeCustom, EnvVars: []string{myOwnerVar}}},
			want: []string{myOwnerVar},
		},
		{
			name: "PII redaction adds the custom list, with no duplicates",
			org: &Organization{
				PIIRedaction:    true,
				EnvVarRedaction: &EnvVarRedaction{Mode: envredaction.ModeCustom, EnvVars: []string{myOwnerVar, known[0]}},
			},
			want: append([]string{myOwnerVar}, known...),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.org.RedactedEnvVars()
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.want, got)
		})
	}

	t.Run("does not change the stored list", func(t *testing.T) {
		stored := []string{"B", "A", "B"}
		org := &Organization{EnvVarRedaction: &EnvVarRedaction{Mode: envredaction.ModeCustom, EnvVars: stored}}
		got, err := org.RedactedEnvVars()
		require.NoError(t, err)
		assert.Equal(t, []string{"A", "B"}, got)
		assert.Equal(t, []string{"B", "A", "B"}, stored)
	})
}

// stubPredicate returns only the materials, which is all that the PII check reads from the predicate
type stubPredicate struct {
	chainloop.NormalizablePredicate
	materials []*chainloop.NormalizedMaterial
}

func (p *stubPredicate) GetMaterials() []*chainloop.NormalizedMaterial {
	return p.materials
}

func TestValidatePIIRedaction(t *testing.T) {
	gitHead := func(name, email string) *intoto.ResourceDescriptor {
		annotations, err := structpb.NewStruct(map[string]any{
			chainloop.SubjectGitAnnotationAuthorName:  name,
			chainloop.SubjectGitAnnotationAuthorEmail: email,
		})
		require.NoError(t, err)
		return &intoto.ResourceDescriptor{Name: chainloop.SubjectGitHead, Annotations: annotations}
	}

	prInfo := func(name string, marked bool) *chainloop.NormalizedMaterial {
		m := &chainloop.NormalizedMaterial{Name: name, Type: schemaapi.CraftingSchema_Material_CHAINLOOP_PR_INFO.String(), Annotations: map[string]string{}}
		if marked {
			m.Annotations[attestationapi.AnnotationMaterialPIIRedacted] = attestationapi.AnnotationValueTrue
		}
		return m
	}

	redacted := envredaction.RedactedValue
	piiOn := &Organization{PIIRedaction: true}

	testCases := []struct {
		name      string
		org       *Organization
		subjects  []*intoto.ResourceDescriptor
		materials []*chainloop.NormalizedMaterial
		wantErr   string
	}{
		{name: "nil organization", subjects: []*intoto.ResourceDescriptor{gitHead("John", "john@example.com")}},
		{
			name:      "setting off accepts clear values",
			org:       &Organization{},
			subjects:  []*intoto.ResourceDescriptor{gitHead("John", "john@example.com")},
			materials: []*chainloop.NormalizedMaterial{prInfo("pr", false)},
		},
		{
			name:      "redacted author and marked PR info are accepted",
			org:       piiOn,
			subjects:  []*intoto.ResourceDescriptor{gitHead(redacted, redacted)},
			materials: []*chainloop.NormalizedMaterial{prInfo("pr", true)},
		},
		{
			name:     "empty email is accepted",
			org:      piiOn,
			subjects: []*intoto.ResourceDescriptor{gitHead(redacted, "")},
		},
		{name: "no commit and no PR info is accepted", org: piiOn},
		{
			name:     "clear author name is rejected",
			org:      piiOn,
			subjects: []*intoto.ResourceDescriptor{gitHead("John", redacted)},
			wantErr:  clearNameErr,
		},
		{
			name:     "clear author email is rejected",
			org:      piiOn,
			subjects: []*intoto.ResourceDescriptor{gitHead(redacted, "john@example.com")},
			wantErr:  "the commit author email must be redacted",
		},
		{
			name:      "all violations are named",
			org:       piiOn,
			subjects:  []*intoto.ResourceDescriptor{gitHead("John", "john@example.com")},
			materials: []*chainloop.NormalizedMaterial{prInfo("pr-1", false), prInfo("pr-2", true)},
			wantErr:   `the commit author name, the commit author email, the PR info material "pr-1" must be redacted`,
		},
		{
			name:     "a second git.head subject with a clear author is rejected",
			org:      piiOn,
			subjects: []*intoto.ResourceDescriptor{gitHead(redacted, redacted), gitHead("John", "")},
			wantErr:  clearNameErr,
		},
		{
			name: "an author that is not a string is rejected",
			org:  piiOn,
			subjects: func() []*intoto.ResourceDescriptor {
				annotations, err := structpb.NewStruct(map[string]any{chainloop.SubjectGitAnnotationAuthorName: map[string]any{"first": "John"}})
				require.NoError(t, err)
				return []*intoto.ResourceDescriptor{{Name: chainloop.SubjectGitHead, Annotations: annotations}}
			}(),
			wantErr: clearNameErr,
		},
		{
			name:      "other materials are not checked",
			org:       piiOn,
			materials: []*chainloop.NormalizedMaterial{{Name: "image", Type: schemaapi.CraftingSchema_Material_SBOM_CYCLONEDX_JSON.String()}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePIIRedaction(tc.org, &intoto.Statement{Subject: tc.subjects}, &stubPredicate{materials: tc.materials})
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.True(t, IsErrValidation(err))
			assert.ErrorContains(t, err, tc.wantErr)
		})
	}
}
