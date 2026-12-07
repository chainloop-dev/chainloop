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
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/pkg/auditor"
)

// SetNow overrides the clock of the use case in tests
func (uc *LoginHandoffUseCase) SetNow(now func() time.Time) {
	uc.now = now
}

// RecordAuditEvents makes the use case record the audit events that it dispatches.
// The returned function lists the recorded events of the given action type.
func (uc *OrganizationUseCase) RecordAuditEvents(actionType string) func() []*auditor.AuditEventPayload {
	a, p := newRecordingAuditor()
	uc.auditor = a

	return func() []*auditor.AuditEventPayload {
		var events []*auditor.AuditEventPayload
		for _, e := range p.published {
			if e.Data.ActionType == actionType {
				events = append(events, e.Data)
			}
		}

		return events
	}
}
