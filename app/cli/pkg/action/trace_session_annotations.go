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

package action

import (
	"context"
	"slices"
	"strings"

	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
)

// attestationPusher pushes the attestation that is in progress, with the
// given runtime annotations added at the attestation level.
type attestationPusher interface {
	Push(ctx context.Context, annotations map[string]string) (*AttestationResult, error)
}

// pushSessionAttestation pushes the session attestation with the ids of its
// AI coding sessions as an attestation annotation (api.AnnotationAISessionIDs).
func pushSessionAttestation(ctx context.Context, pusher attestationPusher, sessions []sessionEvidence, attested []string) (*AttestationResult, error) {
	return pusher.Push(ctx, aiSessionAnnotations(sessions, attested))
}

// aiSessionAnnotations returns the attestation annotations that identify the
// AI coding sessions added to the attestation. One attestation can hold more
// than one session material, so the value lists every id, sorted and
// comma-joined. Each id is the data.session.id of its session material, so
// it agrees with what a reader of the material gets.
//
// An id that is empty or that contains a comma is left out, because it cannot
// be read back from the list; a reader can still download that material. It
// returns nil when no id is left.
func aiSessionAnnotations(sessions []sessionEvidence, attested []string) map[string]string {
	ids := make([]string, 0, len(attested))
	for _, se := range sessions {
		if se.evidence == nil || !slices.Contains(attested, se.sessionID) {
			continue
		}

		id := se.evidence.Data.Session.ID
		if id == "" || strings.Contains(id, ",") {
			continue
		}
		ids = append(ids, id)
	}

	if len(ids) == 0 {
		return nil
	}

	slices.Sort(ids)

	return map[string]string{api.AnnotationAISessionIDs: strings.Join(slices.Compact(ids), ",")}
}
