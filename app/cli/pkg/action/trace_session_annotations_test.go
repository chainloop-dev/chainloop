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
	"errors"
	"testing"

	api "github.com/chainloop-dev/chainloop/pkg/attestation/crafter/api/attestation/v1"
	"github.com/chainloop-dev/chainloop/pkg/attestation/crafter/materials/aicodingsession"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sessionWithEvidenceID returns the push entry of one session. The evidence
// carries its own id, which is the data.session.id of the session material.
func sessionWithEvidenceID(sessionID, evidenceID string) sessionEvidence {
	return sessionEvidence{
		sessionID: sessionID,
		evidence: &aicodingsession.Evidence{
			Data: aicodingsession.Data{Session: aicodingsession.Session{ID: evidenceID}},
		},
	}
}

func TestAISessionAnnotations(t *testing.T) {
	testCases := []struct {
		name     string
		sessions []sessionEvidence
		attested []string
		want     map[string]string
	}{
		{
			name:     "one session",
			sessions: []sessionEvidence{sessionWithEvidenceID("s1", "s1")},
			attested: []string{"s1"},
			want:     map[string]string{api.AnnotationAISessionIDs: "s1"},
		},
		{
			name: "more than one session is sorted and comma-joined",
			sessions: []sessionEvidence{
				sessionWithEvidenceID("ses_b", "ses_b"),
				sessionWithEvidenceID("ses_a", "ses_a"),
			},
			attested: []string{"ses_b", "ses_a"},
			want:     map[string]string{api.AnnotationAISessionIDs: "ses_a,ses_b"},
		},
		{
			name:     "the id comes from the session material, not from the trace state",
			sessions: []sessionEvidence{sessionWithEvidenceID("state-id", "material-id")},
			attested: []string{"state-id"},
			want:     map[string]string{api.AnnotationAISessionIDs: "material-id"},
		},
		{
			name: "a session that was not added to the attestation is left out",
			sessions: []sessionEvidence{
				sessionWithEvidenceID("s1", "s1"),
				sessionWithEvidenceID("s2", "s2"),
			},
			attested: []string{"s2"},
			want:     map[string]string{api.AnnotationAISessionIDs: "s2"},
		},
		{
			name: "a repeated id is recorded once",
			sessions: []sessionEvidence{
				sessionWithEvidenceID("s1", "same"),
				sessionWithEvidenceID("s2", "same"),
			},
			attested: []string{"s1", "s2"},
			want:     map[string]string{api.AnnotationAISessionIDs: "same"},
		},
		{
			name: "an empty id or an id with a comma is left out",
			sessions: []sessionEvidence{
				sessionWithEvidenceID("s1", ""),
				sessionWithEvidenceID("s2", "a,b"),
				sessionWithEvidenceID("s3", "s3"),
				{sessionID: "s4"},
			},
			attested: []string{"s1", "s2", "s3", "s4"},
			want:     map[string]string{api.AnnotationAISessionIDs: "s3"},
		},
		{
			name:     "no usable id gives no annotation",
			sessions: []sessionEvidence{sessionWithEvidenceID("s1", "")},
			attested: []string{"s1"},
			want:     nil,
		},
		{
			name:     "no attested session gives no annotation",
			sessions: []sessionEvidence{sessionWithEvidenceID("s1", "s1")},
			attested: nil,
			want:     nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, aiSessionAnnotations(tc.sessions, tc.attested))
		})
	}
}

// fakeAttestationPusher records the annotations that a push was given.
type fakeAttestationPusher struct {
	annotations map[string]string
	calls       int
	err         error
}

func (f *fakeAttestationPusher) Push(_ context.Context, annotations map[string]string) (*AttestationResult, error) {
	f.calls++
	f.annotations = annotations
	if f.err != nil {
		return nil, f.err
	}

	return &AttestationResult{}, nil
}

func TestPushSessionAttestation(t *testing.T) {
	sessions := []sessionEvidence{
		sessionWithEvidenceID("ses_2", "ses_2"),
		sessionWithEvidenceID("ses_1", "ses_1"),
		sessionWithEvidenceID("ses_3", "ses_3"),
	}

	t.Run("the pushed attestation carries the ids of the attested sessions", func(t *testing.T) {
		pusher := &fakeAttestationPusher{}

		res, err := pushSessionAttestation(context.Background(), pusher, sessions, []string{"ses_2", "ses_1"})
		require.NoError(t, err)
		require.NotNil(t, res)

		assert.Equal(t, 1, pusher.calls)
		assert.Equal(t, map[string]string{api.AnnotationAISessionIDs: "ses_1,ses_2"}, pusher.annotations)
	})

	t.Run("a push error is returned", func(t *testing.T) {
		pusher := &fakeAttestationPusher{err: errors.New("boom")}

		_, err := pushSessionAttestation(context.Background(), pusher, sessions, []string{"ses_1"})
		require.ErrorContains(t, err, "boom")
	})
}
