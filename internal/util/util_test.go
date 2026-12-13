// Copyright 2026 berquerant.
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

package util_test

import (
	"testing"

	"github.com/berquerant/daemonjob/internal/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureInstance(t *testing.T) {
	type sample struct{ V int }

	ptr := util.EnsureInstance[*sample]()
	require.NotNil(t, ptr)
	assert.Equal(t, 0, ptr.V)

	val := util.EnsureInstance[sample]()
	assert.Equal(t, sample{}, val)
}

func TestCommonLabels(t *testing.T) {
	labels := util.CommonLabels()
	assert.Equal(t, map[string]string{
		"app.kubernetes.io/name":       "daemonjob",
		"app.kubernetes.io/managed-by": "daemonjob-controller",
	}, labels)

	// Mutating returned map must not affect subsequent calls.
	labels["extra"] = "x"
	assert.NotContains(t, util.CommonLabels(), "extra")
}
