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

package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPricingEmbedLoads(t *testing.T) {
	require.NotEmpty(t, pricingVersion, "pricingVersion should be populated from pricing.json")
	require.NotEmpty(t, pricing, "pricing map should be populated from pricing.json")

	assert.NotZero(t, defaultPricing.Input, "defaultPricing should resolve to a non-zero entry")
	assert.NotZero(t, defaultPricing.Output)

	opus, ok := pricing["claude-opus-4-7"]
	require.True(t, ok, "expected claude-opus-4-7 in embedded pricing table")
	assert.Equal(t, 5.00, opus.Input)
	assert.Equal(t, 25.00, opus.Output)
	assert.Equal(t, 6.25, opus.CacheWrite)
	assert.Equal(t, 10.00, opus.CacheWrite1h)
	assert.Equal(t, 0.50, opus.CacheRead)

	opus5, ok := pricing["claude-opus-5"]
	require.True(t, ok, "expected claude-opus-5 in embedded pricing table")
	assert.Equal(t, 5.00, opus5.Input)
	assert.Equal(t, 25.00, opus5.Output)

	sonnet5, ok := pricing["claude-sonnet-5"]
	require.True(t, ok, "expected claude-sonnet-5 in embedded pricing table")
	assert.Equal(t, 2.00, sonnet5.Input)
	assert.Equal(t, 10.00, sonnet5.Output)
	assert.Equal(t, 2.50, sonnet5.CacheWrite)
	assert.Equal(t, 4.00, sonnet5.CacheWrite1h)
	assert.Equal(t, 0.20, sonnet5.CacheRead)
}

func TestPricingModelRates(t *testing.T) {
	testCases := []struct {
		model string
		want  modelPricing
	}{
		{"claude-fable-5-2", modelPricing{Input: 8.00, Output: 40.00, CacheWrite: 10.00, CacheWrite1h: 16.00, CacheRead: 0.20}},
		{"claude-mythos-5-2", modelPricing{Input: 8.00, Output: 40.00, CacheWrite: 10.00, CacheWrite1h: 16.00, CacheRead: 0.20}},
		{"claude-fable-5-1", modelPricing{Input: 10.00, Output: 50.00, CacheWrite: 12.50, CacheWrite1h: 20.00, CacheRead: 0.25}},
		{"claude-mythos-5-1", modelPricing{Input: 10.00, Output: 50.00, CacheWrite: 12.50, CacheWrite1h: 20.00, CacheRead: 0.25}},
		{"claude-opus-5-6", modelPricing{Input: 4.00, Output: 20.00, CacheWrite: 5.00, CacheWrite1h: 8.00, CacheRead: 0.20}},
		{"claude-opus-5-5", modelPricing{Input: 4.00, Output: 20.00, CacheWrite: 5.00, CacheWrite1h: 8.00, CacheRead: 0.20}},
		{"claude-sonnet-5-6", modelPricing{Input: 2.00, Output: 10.00, CacheWrite: 2.50, CacheWrite1h: 4.00, CacheRead: 0.10}},
		{"claude-sonnet-5-5", modelPricing{Input: 2.00, Output: 10.00, CacheWrite: 2.50, CacheWrite1h: 4.00, CacheRead: 0.10}},
		{"claude-haiku-5-5", modelPricing{Input: 0.10, Output: 0.50, CacheWrite: 0.125, CacheWrite1h: 0.20, CacheRead: 0.01}},
	}

	for _, tc := range testCases {
		t.Run(tc.model, func(t *testing.T) {
			got, ok := pricing[tc.model]
			require.True(t, ok, "expected %s in embedded pricing table", tc.model)
			got.LongContext, got.LongContextThreshold = nil, 0
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPricingLongContextRates(t *testing.T) {
	haiku, ok := pricing[haiku55]
	require.True(t, ok)
	assert.Equal(t, 100_000, haiku.LongContextThreshold)
	require.NotNil(t, haiku.LongContext)
	assert.Equal(t, modelPricing{Input: 0.50, Output: 2.50, CacheWrite: 0.625, CacheWrite1h: 1.00, CacheRead: 0.05}, *haiku.LongContext)

	sonnet, ok := pricing["claude-sonnet-5-5"]
	require.True(t, ok)
	assert.Nil(t, sonnet.LongContext)
}
