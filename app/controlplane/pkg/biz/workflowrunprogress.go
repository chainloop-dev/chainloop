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
	schemav1 "github.com/chainloop-dev/chainloop/app/controlplane/api/workflowcontract/v1"
)

type WorkflowRunMaterialRequirement string

const (
	WorkflowRunMaterialRequired      WorkflowRunMaterialRequirement = "required"
	WorkflowRunMaterialOptional      WorkflowRunMaterialRequirement = "optional"
	WorkflowRunMaterialOneOfGroup    WorkflowRunMaterialRequirement = "one_of_group"
	WorkflowRunMaterialNotInContract WorkflowRunMaterialRequirement = "not_in_contract"
)

type WorkflowRunMaterialStatus string

const (
	WorkflowRunMaterialMissing  WorkflowRunMaterialStatus = "missing"
	WorkflowRunMaterialProvided WorkflowRunMaterialStatus = "provided"
	WorkflowRunMaterialFailed   WorkflowRunMaterialStatus = "failed"
)

// WorkflowRunProgress is the progress of a run in progress, ready to show.
type WorkflowRunProgress struct {
	// One row for each expected material, in contract order, then the materials not in the contract
	Materials []*WorkflowRunProgressMaterial
	// Required materials, where a group of materials counts once
	RequiredTotal    int32
	RequiredProvided int32
	// Results of the attestation policies evaluated at init
	AttestationPolicies *WorkflowRunEventPolicyCounts
}

type WorkflowRunProgressMaterial struct {
	Name         string
	MaterialType string
	Requirement  WorkflowRunMaterialRequirement
	// Set when the requirement is one of a group
	Group  string
	Status WorkflowRunMaterialStatus
	// Value and policy results of the last successful add
	Value    string
	Policies *WorkflowRunEventPolicyCounts
	// Error of the last add, when it failed
	LastError      string
	FailedAttempts int32
}

// contractExpectedMaterials returns the materials of a contract version. It is the fallback
// for a run whose start event does not list the materials that init resolved, for example
// a run of an older CLI. It does not have the materials of the policy groups.
//
//nolint:staticcheck // the V1 schema is the fallback for contracts with no V2 body
func contractExpectedMaterials(c *Contract) []*WorkflowRunEventExpectedMaterial {
	var materials []*schemav1.CraftingSchema_Material
	switch {
	case c == nil:
	case c.isV2Schema():
		materials = c.Schemav2.GetSpec().GetMaterials()
	case c.isV1Schema():
		materials = c.Schema.GetMaterials()
	}

	out := make([]*WorkflowRunEventExpectedMaterial, 0, len(materials))
	for _, m := range materials {
		out = append(out, &WorkflowRunEventExpectedMaterial{
			Name: m.GetName(), MaterialType: m.GetType().String(), Optional: m.GetOptional(), Group: m.GetGroup(),
		})
	}

	return out
}

// BuildWorkflowRunProgress joins the expected materials with the material events of a run.
// The expected materials come from the start event, which lists them as init resolved them,
// contract and policy groups. A run with no such list uses the materials of its contract.
func BuildWorkflowRunProgress(contract *Contract, events []*WorkflowRunEvent) *WorkflowRunProgress {
	progress := &WorkflowRunProgress{}
	var expected []*WorkflowRunEventExpectedMaterial

	// the attempts of each material, in the order they were first reported
	type attempts struct {
		lastSuccess *WorkflowRunEvent
		// whether the last add failed, and its error
		lastFailed bool
		lastError  string
		failed     int32
	}
	byName := make(map[string]*attempts)
	var order []string
	for _, e := range events {
		attrs := e.Attributes
		switch {
		case attrs == nil:
		case attrs.Material != nil && attrs.Material.Name != "":
			name := attrs.Material.Name
			a, ok := byName[name]
			if !ok {
				a = &attempts{}
				byName[name] = a
				order = append(order, name)
			}
			switch e.Status {
			case WorkflowRunEventStatusSucceeded:
				a.lastSuccess, a.lastFailed, a.lastError = e, false, ""
			case WorkflowRunEventStatusFailed:
				a.lastFailed, a.lastError = true, e.Message
				a.failed++
			}
		case attrs.Attestation != nil && e.Status == WorkflowRunEventStatusStarted:
			progress.AttestationPolicies = attrs.Attestation.Policies
			if len(attrs.Attestation.ExpectedMaterials) > 0 {
				expected = attrs.Attestation.ExpectedMaterials
			}
		}
	}

	if expected == nil {
		expected = contractExpectedMaterials(contract)
	}
	progress.Materials = make([]*WorkflowRunProgressMaterial, 0, len(expected)+len(order))

	fill := func(m *WorkflowRunProgressMaterial) {
		m.Status = WorkflowRunMaterialMissing
		a, ok := byName[m.Name]
		if !ok {
			return
		}

		m.FailedAttempts, m.LastError = a.failed, a.lastError
		if a.lastFailed {
			m.Status = WorkflowRunMaterialFailed
		}

		// A failed add after a successful one leaves the material in the attestation
		if s := a.lastSuccess; s != nil {
			m.Status = WorkflowRunMaterialProvided
			m.Value = s.Attributes.Material.Value
			m.Policies = s.Attributes.Material.Policies
			if m.MaterialType == "" {
				m.MaterialType = s.Attributes.Material.MaterialType
			}
		}
	}

	inContract := make(map[string]bool, len(expected))
	// A group requires at least one of its materials, so each group counts once
	groupProvided := make(map[string]bool)
	for _, em := range expected {
		inContract[em.Name] = true
		m := &WorkflowRunProgressMaterial{Name: em.Name, MaterialType: em.MaterialType, Requirement: WorkflowRunMaterialRequired}
		switch {
		case em.Group != "":
			m.Requirement, m.Group = WorkflowRunMaterialOneOfGroup, em.Group
		case em.Optional:
			m.Requirement = WorkflowRunMaterialOptional
		}
		fill(m)

		provided := m.Status == WorkflowRunMaterialProvided
		switch m.Requirement {
		case WorkflowRunMaterialOneOfGroup:
			groupProvided[m.Group] = groupProvided[m.Group] || provided
		case WorkflowRunMaterialRequired:
			progress.RequiredTotal++
			if provided {
				progress.RequiredProvided++
			}
		}
		progress.Materials = append(progress.Materials, m)
	}

	for _, provided := range groupProvided {
		progress.RequiredTotal++
		if provided {
			progress.RequiredProvided++
		}
	}

	for _, name := range order {
		if inContract[name] {
			continue
		}
		m := &WorkflowRunProgressMaterial{Name: name, Requirement: WorkflowRunMaterialNotInContract}
		fill(m)
		progress.Materials = append(progress.Materials, m)
	}

	return progress
}
