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

package controller_test

import (
	"testing"

	"github.com/berquerant/daemonjob/internal/controller"
	"github.com/stretchr/testify/assert"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	testCondAvailable   = "Available"
	testCondDegraded    = "Degraded"
	testCondProgressing = "Progressing"
	testReasonNotFound  = "NotFound"
	testObservedGen     = int64(7)
)

type testStatusWrapper struct {
	c []metav1.Condition
	s *controller.Status
}

func newTestStatusWrapper() *testStatusWrapper {
	var w testStatusWrapper
	w.s = controller.NewStatus(&w.c, testCondAvailable, testCondProgressing, testCondDegraded, testReasonNotFound, testObservedGen)
	return &w
}

func newTestCondition(typ string, status metav1.ConditionStatus, reason, message string) metav1.Condition {
	return metav1.Condition{
		Type: typ, Status: status, Reason: reason, Message: message, ObservedGeneration: testObservedGen,
	}
}

func assertConditions(t *testing.T, want, got []metav1.Condition) {
	t.Helper()
	type Cond struct {
		Type               string
		Status             metav1.ConditionStatus
		Reason             string
		Message            string
		ObservedGeneration int64
	}
	asCond := func(c metav1.Condition) Cond {
		return Cond{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: c.Message, ObservedGeneration: c.ObservedGeneration}
	}
	w := make([]Cond, len(want))
	g := make([]Cond, len(got))
	for i, x := range want {
		w[i] = asCond(x)
	}
	for i, x := range got {
		g[i] = asCond(x)
	}
	assert.Equal(t, w, g)
}

func TestStatusState(t *testing.T) {
	tests := []struct {
		name       string
		conditions []metav1.Condition
		want       string
		unknown    bool
	}{
		{name: "empty conditions", unknown: true},
		{name: "no true statuses", conditions: []metav1.Condition{newTestCondition(testCondAvailable, metav1.ConditionFalse, "", "")}, unknown: true},
		{name: "progressing", conditions: []metav1.Condition{newTestCondition(testCondProgressing, metav1.ConditionTrue, "", "")}, want: testCondProgressing},
		{
			name: "degraded",
			conditions: []metav1.Condition{
				newTestCondition(testCondProgressing, metav1.ConditionTrue, "", ""),
				newTestCondition(testCondDegraded, metav1.ConditionTrue, "", ""),
			},
			want: testCondDegraded,
		},
		{
			name: "available",
			conditions: []metav1.Condition{
				newTestCondition(testCondAvailable, metav1.ConditionTrue, "", ""),
				newTestCondition(testCondProgressing, metav1.ConditionTrue, "", ""),
				newTestCondition(testCondDegraded, metav1.ConditionFalse, "", ""),
			},
			want: testCondAvailable,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStatusWrapper()
			s.s.Set(tc.conditions...)
			got, ok := s.s.State()
			if tc.unknown {
				assert.False(t, ok)
				return
			}
			assert.True(t, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestStatusMutators(t *testing.T) {
	t.Run("SetProgressing", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.SetProgressing("REASON", "MESSAGE")
		assertConditions(t, []metav1.Condition{
			newTestCondition(testCondProgressing, metav1.ConditionTrue, "REASON", "MESSAGE"),
			newTestCondition(testCondAvailable, metav1.ConditionFalse, "REASON", ""),
			newTestCondition(testCondDegraded, metav1.ConditionFalse, "REASON", ""),
		}, s.c)
	})

	t.Run("SetProgressing after SetNotFound transitions State to progressing", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.SetNotFound("Job")
		st, ok := s.s.State()
		assert.True(t, ok)
		assert.Equal(t, testCondDegraded, st)
		s.s.SetProgressing("Broadcasting", "Broadcast is running")
		st, ok = s.s.State()
		assert.True(t, ok)
		assert.Equal(t, testCondProgressing, st)
	})

	t.Run("SetNotFound", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.SetNotFound("NAME")
		assertConditions(t, []metav1.Condition{
			newTestCondition(testCondAvailable, metav1.ConditionFalse, testReasonNotFound, ""),
			newTestCondition(testCondDegraded, metav1.ConditionTrue, testReasonNotFound, "NAME is not found"),
			newTestCondition(testCondProgressing, metav1.ConditionFalse, testReasonNotFound, ""),
		}, s.c)
	})

	t.Run("SetPair ok", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.SetPair(true, "REASON", "MESSAGE")
		assertConditions(t, []metav1.Condition{
			newTestCondition(testCondAvailable, metav1.ConditionTrue, "REASON", "MESSAGE"),
			newTestCondition(testCondDegraded, metav1.ConditionFalse, "REASON", ""),
			newTestCondition(testCondProgressing, metav1.ConditionFalse, "REASON", ""),
		}, s.c)
	})

	t.Run("SetPair not ok", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.SetPair(false, "REASON", "MESSAGE")
		assertConditions(t, []metav1.Condition{
			newTestCondition(testCondAvailable, metav1.ConditionFalse, "REASON", ""),
			newTestCondition(testCondDegraded, metav1.ConditionTrue, "REASON", "MESSAGE"),
			newTestCondition(testCondProgressing, metav1.ConditionFalse, "REASON", ""),
		}, s.c)
	})

	t.Run("Set", func(t *testing.T) {
		s := newTestStatusWrapper()
		s.s.Set()
		assert.Zero(t, s.c)
		c1 := newTestCondition(testCondAvailable, metav1.ConditionTrue, "", "")
		c2 := newTestCondition(testCondDegraded, metav1.ConditionFalse, "", "")
		s.s.Set(c1)
		assertConditions(t, []metav1.Condition{c1}, s.c)
		s.s.Set(c2)
		assertConditions(t, []metav1.Condition{c1, c2}, s.c)
	})
}

func TestConditionStatus(t *testing.T) {
	assert.Equal(t, metav1.ConditionTrue, controller.ConditionStatus(true))
	assert.Equal(t, metav1.ConditionFalse, controller.ConditionStatus(false))
}

func TestCheckJobStatus(t *testing.T) {
	tests := []struct {
		name       string
		conditions []batchv1.JobCondition
		want       *controller.JobStatus
	}{
		{name: "progressing", conditions: []batchv1.JobCondition{}, want: &controller.JobStatus{Type: controller.JobStatusProgressing}},
		{
			name:       "complete",
			conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, Reason: "CompletionsReached", Message: "Reached expected number of succeeded pods"}},
			want:       &controller.JobStatus{Type: controller.JobStatusComplete, Reason: "CompletionsReached", Message: "Reached expected number of succeeded pods"},
		},
		{
			name:       "failed",
			conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit"}},
			want:       &controller.JobStatus{Type: controller.JobStatusFailed, Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit"},
		},
		{
			name:       "ignore status false",
			conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionFalse, Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit"}},
			want:       &controller.JobStatus{Type: controller.JobStatusProgressing},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, controller.CheckJobStatus(tc.conditions))
		})
	}
}
