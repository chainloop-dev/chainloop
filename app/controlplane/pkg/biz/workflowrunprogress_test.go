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

	schemav1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	progressSBOM      = "sbom"
	progressImage     = "image"
	progressCycloneDX = "SBOM_CYCLONEDX_JSON"
	progressDupErr    = "material already exists in the attestation"
	progressSBOMFile  = "sbom.json"
	progressNotes     = "notes"
)

var progressImageType = schemav1.CraftingSchema_Material_CONTAINER_IMAGE.String()

func TestBuildWorkflowRunProgress(t *testing.T) {
	added := func(name, value string) *WorkflowRunEvent {
		return &WorkflowRunEvent{Status: WorkflowRunEventStatusSucceeded, Attributes: &WorkflowRunEventAttributes{
			Material: &WorkflowRunEventMaterialAttributes{Name: name, MaterialType: progressCycloneDX, Value: value},
		}}
	}
	failed := func(name, msg string) *WorkflowRunEvent {
		return &WorkflowRunEvent{Status: WorkflowRunEventStatusFailed, Message: msg, Attributes: &WorkflowRunEventAttributes{
			Material: &WorkflowRunEventMaterialAttributes{Name: name},
		}}
	}
	started := func(expected ...*WorkflowRunEventExpectedMaterial) *WorkflowRunEvent {
		return &WorkflowRunEvent{Status: WorkflowRunEventStatusStarted, Attributes: &WorkflowRunEventAttributes{
			Attestation: &WorkflowRunEventAttestationAttributes{ExpectedMaterials: expected},
		}}
	}
	contractOf := func(materials ...*schemav1.CraftingSchema_Material) *Contract {
		return &Contract{Schemav2: &schemav1.CraftingSchemaV2{Spec: &schemav1.CraftingSchemaV2Spec{Materials: materials}}}
	}
	contract := contractOf(&schemav1.CraftingSchema_Material{Name: progressSBOM, Type: schemav1.CraftingSchema_Material_SBOM_CYCLONEDX_JSON})

	testCases := []struct {
		name     string
		contract *Contract
		events   []*WorkflowRunEvent
		// the material to check, and what it must be
		material string
		want     *WorkflowRunProgressMaterial
		// required counts of the whole run
		wantTotal, wantProvided int32
	}{
		{
			name: "no add yet", contract: contract, events: []*WorkflowRunEvent{started()},
			material: progressSBOM, wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired, Status: WorkflowRunMaterialMissing},
		},
		{
			// a custom step with the name of a material is not an add of that material
			name: "custom event with the name of a material", contract: contract,
			events: []*WorkflowRunEvent{started(), {
				Type: WorkflowRunEventTypeCustom, Key: progressSBOM, Status: WorkflowRunEventStatusFailed, Message: "scan failed",
			}},
			material: progressSBOM, wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired, Status: WorkflowRunMaterialMissing},
		},
		{
			name: "failed add, never provided", contract: contract, events: []*WorkflowRunEvent{failed(progressSBOM, "bad bomFormat")},
			material: progressSBOM, wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialFailed, LastError: "bad bomFormat", FailedAttempts: 1},
		},
		{
			name: "failed add with no error text", contract: contract, events: []*WorkflowRunEvent{failed(progressSBOM, "")},
			material: progressSBOM, wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialFailed, FailedAttempts: 1},
		},
		{
			name: "failed add, then a successful one", contract: contract,
			events:   []*WorkflowRunEvent{failed(progressSBOM, "bad bomFormat"), added(progressSBOM, progressSBOMFile)},
			material: progressSBOM, wantTotal: 1, wantProvided: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialProvided, Value: progressSBOMFile, FailedAttempts: 1},
		},
		{
			name: "successful add, then a rejected duplicate add", contract: contract,
			events:   []*WorkflowRunEvent{added(progressSBOM, progressSBOMFile), failed(progressSBOM, progressDupErr)},
			material: progressSBOM, wantTotal: 1, wantProvided: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialProvided, Value: progressSBOMFile, LastError: progressDupErr, FailedAttempts: 1},
		},
		{
			name: "successful add, then a failed replacement", contract: contract,
			events:   []*WorkflowRunEvent{added(progressSBOM, progressSBOMFile), failed(progressSBOM, "invalid CycloneDX document")},
			material: progressSBOM, wantTotal: 1, wantProvided: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialProvided, Value: progressSBOMFile, LastError: "invalid CycloneDX document", FailedAttempts: 1},
		},
		{
			name: "material that only a policy group requires, from the start event",
			// the contract has no materials, init resolved the one of the policy group
			events:   []*WorkflowRunEvent{started(&WorkflowRunEventExpectedMaterial{Name: progressSBOM, MaterialType: progressCycloneDX})},
			material: progressSBOM, wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired, Status: WorkflowRunMaterialMissing},
		},
		{
			name:     "provided policy group material is in the contract",
			events:   []*WorkflowRunEvent{started(&WorkflowRunEventExpectedMaterial{Name: progressSBOM, MaterialType: progressCycloneDX}), added(progressSBOM, progressSBOMFile)},
			material: progressSBOM, wantTotal: 1, wantProvided: 1,
			want: &WorkflowRunProgressMaterial{Name: progressSBOM, MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialRequired,
				Status: WorkflowRunMaterialProvided, Value: progressSBOMFile},
		},
		{
			name: "the start event list wins over the contract",
			// declared in the contract and resolved again by init, it shows once
			contract: contract,
			events: []*WorkflowRunEvent{started(
				&WorkflowRunEventExpectedMaterial{Name: progressSBOM, MaterialType: progressCycloneDX},
				&WorkflowRunEventExpectedMaterial{Name: progressImage, MaterialType: progressImageType},
			)},
			material: progressImage, wantTotal: 2,
			want: &WorkflowRunProgressMaterial{Name: progressImage, MaterialType: progressImageType, Requirement: WorkflowRunMaterialRequired, Status: WorkflowRunMaterialMissing},
		},
		{
			name:     "material not in the contract",
			contract: contract, events: []*WorkflowRunEvent{added("build-log", "build.log")},
			material: "build-log", wantTotal: 1,
			want: &WorkflowRunProgressMaterial{Name: "build-log", MaterialType: progressCycloneDX, Requirement: WorkflowRunMaterialNotInContract,
				Status: WorkflowRunMaterialProvided, Value: "build.log"},
		},
		{
			name: "a group counts once, provided when one of its materials is",
			contract: contractOf(
				&schemav1.CraftingSchema_Material{Name: "spdx", Type: schemav1.CraftingSchema_Material_SBOM_SPDX_JSON, Group: progressSBOM},
				&schemav1.CraftingSchema_Material{Name: "cyclonedx", Type: schemav1.CraftingSchema_Material_SBOM_CYCLONEDX_JSON, Group: progressSBOM},
				&schemav1.CraftingSchema_Material{Name: progressNotes, Type: schemav1.CraftingSchema_Material_STRING, Optional: true},
			),
			events:   []*WorkflowRunEvent{added("cyclonedx", "bom.json")},
			material: progressNotes, wantTotal: 1, wantProvided: 1,
			want: &WorkflowRunProgressMaterial{Name: progressNotes, MaterialType: "STRING", Requirement: WorkflowRunMaterialOptional, Status: WorkflowRunMaterialMissing},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildWorkflowRunProgress(tc.contract, tc.events)
			assert.Equal(t, tc.wantTotal, got.RequiredTotal)
			assert.Equal(t, tc.wantProvided, got.RequiredProvided)

			var m *WorkflowRunProgressMaterial
			for _, gm := range got.Materials {
				if gm.Name == tc.material {
					require.Nil(t, m, "each material shows once")
					m = gm
				}
			}
			require.NotNil(t, m)
			assert.Equal(t, tc.want, m)
		})
	}
}

func TestBuildWorkflowRunProgressAttestationPolicies(t *testing.T) {
	counts := &WorkflowRunEventPolicyCounts{Evaluated: 2, Passed: 2}
	got := BuildWorkflowRunProgress(nil, []*WorkflowRunEvent{{
		Status:     WorkflowRunEventStatusStarted,
		Attributes: &WorkflowRunEventAttributes{Attestation: &WorkflowRunEventAttestationAttributes{Policies: counts}},
	}})
	assert.Equal(t, counts, got.AttestationPolicies)
	assert.Empty(t, got.Materials)
}

//nolint:staticcheck // the V1 schema is the fallback for contracts with no V2 body
func TestContractExpectedMaterials(t *testing.T) {
	material := &schemav1.CraftingSchema_Material{Name: progressSBOM, Type: schemav1.CraftingSchema_Material_SBOM_CYCLONEDX_JSON, Optional: true}
	want := []*WorkflowRunEventExpectedMaterial{{Name: progressSBOM, MaterialType: progressCycloneDX, Optional: true}}

	testCases := []struct {
		name     string
		contract *Contract
		want     []*WorkflowRunEventExpectedMaterial
	}{
		{name: "V1 contract", contract: &Contract{Schema: &schemav1.CraftingSchema{Materials: []*schemav1.CraftingSchema_Material{material}}}, want: want},
		{name: "V2 contract", contract: &Contract{Schemav2: &schemav1.CraftingSchemaV2{Spec: &schemav1.CraftingSchemaV2Spec{Materials: []*schemav1.CraftingSchema_Material{material}}}}, want: want},
		{name: "no contract", want: []*WorkflowRunEventExpectedMaterial{}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, contractExpectedMaterials(tc.contract))
		})
	}
}
