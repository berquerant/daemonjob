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

package controller

import (
	"strings"
	"testing"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/stretchr/testify/assert"
)

func TestBroadcastClusterRoleBindingName(t *testing.T) {
	t.Run("distinct names when namespace and cr name share hyphen boundaries", func(t *testing.T) {
		a := broadcastClusterRoleBindingName("foo", "bar-baz", DaemonJobResourceSuffix)
		b := broadcastClusterRoleBindingName("foo-bar", "baz", DaemonJobResourceSuffix)
		assert.NotEqual(t, a, b)
		assert.LessOrEqual(t, len(a), 63)
		assert.LessOrEqual(t, len(b), 63)
	})

	t.Run("distinct names across DaemonJob and DaemonCronJob suffixes", func(t *testing.T) {
		a := broadcastClusterRoleBindingName("default", "sample", DaemonJobResourceSuffix)
		b := broadcastClusterRoleBindingName("default", "sample", DaemonCronJobResourceSuffix)
		assert.NotEqual(t, a, b)
	})

	t.Run("bounded length for long namespace and resource names", func(t *testing.T) {
		longNS := strings.Repeat("a", 50)
		longName := strings.Repeat("b", 50)
		got := broadcastClusterRoleBindingName(longNS, longName, DaemonCronJobResourceSuffix)
		assert.LessOrEqual(t, len(got), 63)
		assert.False(t, strings.HasPrefix(got, "-"))
		assert.False(t, strings.HasSuffix(got, "-"))
	})

	t.Run("no leading or trailing hyphen when namespace or name is empty", func(t *testing.T) {
		for _, tc := range []struct {
			ns, name string
		}{
			{"", "sample"},
			{"default", ""},
			{"", ""},
		} {
			got := broadcastClusterRoleBindingName(tc.ns, tc.name, DaemonJobResourceSuffix)
			assert.NotEmpty(t, got)
			assert.False(t, strings.HasPrefix(got, "-"))
			assert.False(t, strings.HasSuffix(got, "-"))
		}
	})

	t.Run("separate RoleBinding and ClusterRoleBinding role refs", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{
			Namespace: "team-a",
			Name:      "job-1",
		}
		args := NewDaemonJobBroadcastArgs(dj, "broadcast-role", "broadcast-node-role", "img:v1")
		rb := args.RoleBinding()
		crb := args.ClusterRoleBinding()

		assert.Equal(t, "team-a", rb.Namespace)
		assert.Equal(t, "broadcast-role", rb.RoleRef.Name)
		assert.Equal(t, "ClusterRole", rb.RoleRef.Kind)
		assert.Equal(t, "broadcast-node-role", crb.RoleRef.Name)
		assert.Equal(t, "ClusterRole", crb.RoleRef.Kind)
	})
}
