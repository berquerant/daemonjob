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

package broadcast_test

import (
	"context"
	"testing"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/broadcast"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func newRunnerTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, daemonjobv1.AddToScheme(scheme))
	return scheme
}

func newBaseTestNodes() []client.Object {
	return []client.Object{
		&corev1.Node{Name: "node-a", Labels: map[string]string{"pool": "workers"}},
		&corev1.Node{Name: "node-b", Labels: map[string]string{"pool": "workers"}},
		&corev1.Node{Name: "node-c", Labels: map[string]string{"pool": "other"}},
	}
}

func TestRunnerRunDaemonJobSkipsAlreadyExists(t *testing.T) {
	dj := &daemonjobv1.DaemonJob{
		Name: "dj-1", Namespace: "default",
		Spec: daemonjobv1.DaemonJobSpec{
			NodeSelector: map[string]string{"pool": "workers"},
			JobTemplate: daemonjobv1.DaemonJobTemplateSpec{
				Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "main", Image: "busybox"}},
				}}},
			},
		},
	}
	preExisting := &batchv1.Job{Name: "dj-1-dj-node-a", Namespace: "default"}
	c := fake.NewClientBuilder().WithScheme(newRunnerTestScheme(t)).WithObjects(append(newBaseTestNodes(), dj, preExisting)...).Build()
	runner := &broadcast.Runner{
		Client: c,
		Config: &broadcast.Config{SelfName: "dj-1-dj", Namespace: "default", DaemonJobName: "dj-1", ControllerUID: types.UID("uid-1")},
	}
	require.NoError(t, runner.Run(context.Background()))

	var jobs batchv1.JobList
	require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
	assert.Len(t, jobs.Items, 2)
}

func TestRunnerRunDaemonCronJob(t *testing.T) {
	dcj := &daemonjobv1.DaemonCronJob{
		Name: "dcj-1", Namespace: "default",
		Spec: daemonjobv1.DaemonCronJobSpec{
			NodeSelector: map[string]string{"pool": "other"},
			CronJobTemplate: daemonjobv1.DaemonCronJobTemplateSpec{
				Spec: batchv1.CronJobSpec{
					Schedule: "* * * * *",
					JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers:    []corev1.Container{{Name: "main", Image: "busybox"}},
					}}}},
				},
			},
		},
	}
	c := fake.NewClientBuilder().WithScheme(newRunnerTestScheme(t)).WithObjects(append(newBaseTestNodes(), dcj)...).Build()
	runner := &broadcast.Runner{
		Client: c,
		Config: &broadcast.Config{SelfName: "dcj-1-dcj-12345", Namespace: "default", DaemonCronJobName: "dcj-1", ControllerUID: types.UID("uid-2")},
	}
	require.NoError(t, runner.Run(context.Background()))

	var jobs batchv1.JobList
	require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
	require.Len(t, jobs.Items, 1)
	assert.Equal(t, "dcj-1-dcj-12345-node-c", jobs.Items[0].Name)
}

func TestRunnerRunZeroNodesAndMissingCR(t *testing.T) {
	t.Run("succeeds with zero matching nodes", func(t *testing.T) {
		dj := &daemonjobv1.DaemonJob{Name: "dj-none", Namespace: "default", Spec: daemonjobv1.DaemonJobSpec{NodeSelector: map[string]string{"pool": "nonexistent"}}}
		c := fake.NewClientBuilder().WithScheme(newRunnerTestScheme(t)).WithObjects(append(newBaseTestNodes(), dj)...).Build()
		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{SelfName: "dj-none-dj", Namespace: "default", DaemonJobName: "dj-none", ControllerUID: types.UID("uid-3")},
		}
		require.NoError(t, runner.Run(context.Background()))
		var jobs batchv1.JobList
		require.NoError(t, c.List(context.Background(), &jobs, client.InNamespace("default")))
		assert.Empty(t, jobs.Items)
	})

	t.Run("returns error when DaemonJob is not found", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(newRunnerTestScheme(t)).Build()
		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{SelfName: "dj-missing-dj", Namespace: "default", DaemonJobName: "dj-missing", ControllerUID: types.UID("uid-4")},
		}
		err := runner.Run(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get DaemonJob")
	})

	t.Run("returns error when DaemonCronJob is not found", func(t *testing.T) {
		c := fake.NewClientBuilder().WithScheme(newRunnerTestScheme(t)).Build()
		runner := &broadcast.Runner{
			Client: c,
			Config: &broadcast.Config{SelfName: "dcj-missing-dcj", Namespace: "default", DaemonCronJobName: "dcj-missing", ControllerUID: types.UID("uid-5")},
		}
		err := runner.Run(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get DaemonCronJob")
	})
}
