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
	"context"
	"slices"
	"strings"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *DaemonJobReconciler) updateStatus(ctx context.Context, daemonJob *daemonjobv1.DaemonJob) error {
	status := NewStatus(
		&daemonJob.Status.Conditions,
		daemonjobv1.TypeDaemonJobComplete,
		daemonjobv1.TypeDaemonJobProgressing,
		daemonjobv1.TypeDaemonJobDegraded,
		daemonjobv1.ReasonReconciling,
		daemonJob.Generation,
	)
	flush := func() error {
		state, ok := status.State()
		if !ok {
			state = daemonjobv1.TypeDaemonJobUnknown
		}
		daemonJob.Status.State = state
		return r.Status().Update(ctx, daemonJob)
	}

	args := r.broadcastArgs(daemonJob)
	missing, err := r.findMissingBroadcastResource(ctx, args)
	if err != nil {
		return err
	}
	if missing != "" {
		status.SetNotFound(missing)
		return flush()
	}

	job, err := Get[*batchv1.Job](ctx, r.Client, client.ObjectKeyFromObject(args.Job()))
	if err != nil {
		return err
	}
	if err := r.applyBroadcastJobStatus(ctx, daemonJob, job, status); err != nil {
		return err
	}
	return flush()
}

func (r *DaemonJobReconciler) findMissingBroadcastResource(ctx context.Context, args *DaemonJobBroadcastArgs) (string, error) {
	if exist, err := Exist[*corev1.ServiceAccount](ctx, r.Client, client.ObjectKeyFromObject(args.ServiceAccount())); !exist {
		return "ServiceAccount", err
	}
	if exist, err := Exist[*rbacv1.RoleBinding](ctx, r.Client, client.ObjectKeyFromObject(args.RoleBinding())); !exist {
		return "RoleBinding", err
	}
	if exist, err := Exist[*rbacv1.ClusterRoleBinding](ctx, r.Client, client.ObjectKeyFromObject(args.ClusterRoleBinding())); !exist {
		return "ClusterRoleBinding", err
	}
	if exist, err := Exist[*batchv1.Job](ctx, r.Client, client.ObjectKeyFromObject(args.Job())); !exist {
		return "Job", err
	}
	return "", nil
}

func (r *DaemonJobReconciler) applyBroadcastJobStatus(ctx context.Context, daemonJob *daemonjobv1.DaemonJob, job *batchv1.Job, status *Status) error {
	jobStatus := CheckJobStatus(job.Status.Conditions)
	switch jobStatus.Type {
	case JobStatusProgressing:
		status.SetProgressing(daemonjobv1.ReasonBroadcasting, "Broadcast is running")
		return nil
	case JobStatusFailed:
		status.SetPair(false, daemonjobv1.ReasonFailed, r.formatBroadcastFailure(ctx, job, jobStatus))
		return nil
	case JobStatusComplete:
		return r.applyWorkerJobsStatus(ctx, daemonJob, status)
	default:
		status.SetPair(false, daemonjobv1.ReasonUnknown, "Unknown")
		return nil
	}
}

func (r *DaemonJobReconciler) formatBroadcastFailure(ctx context.Context, job *batchv1.Job, jobStatus *JobStatus) string {
	msg := jobStatus.Reason + ": " + jobStatus.Message
	pods, err := ListJobPods(ctx, r.Client, job)
	if err != nil {
		return msg
	}
	var ss []string
	for _, p := range pods.Items {
		if x := CollectTerminationLogs(&p.Status).String(); x != "" {
			ss = append(ss, p.Name+": "+x)
		}
	}
	if len(ss) > 0 {
		msg += "\n" + strings.Join(ss, "\n")
	}
	return msg
}

func (r *DaemonJobReconciler) applyWorkerJobsStatus(ctx context.Context, daemonJob *daemonjobv1.DaemonJob, status *Status) error {
	workerJobs, err := ListDaemonJobWorkerJobs(ctx, r.Client, daemonJob.Namespace, daemonJob.Name)
	if err != nil {
		return err
	}
	type element struct {
		name   string
		status *JobStatus
	}
	elems := make([]element, len(workerJobs.Items))
	for i, x := range workerJobs.Items {
		elems[i] = element{name: x.Name, status: CheckJobStatus(x.Status.Conditions)}
	}
	switch {
	case slices.ContainsFunc(elems, func(x element) bool { return x.status.Type == JobStatusFailed }):
		xs := slices.DeleteFunc(elems, func(x element) bool { return x.status.Type != JobStatusFailed })
		ss := make([]string, len(xs))
		for i, x := range xs {
			ss[i] = x.name + " failed," + x.status.Reason + ": " + x.status.Message
		}
		status.SetPair(false, daemonjobv1.ReasonFailed, "Some jobs failed\n"+strings.Join(ss, "\n"))
	case slices.ContainsFunc(elems, func(x element) bool { return x.status.Type == JobStatusProgressing }):
		xs := slices.DeleteFunc(elems, func(x element) bool { return x.status.Type != JobStatusProgressing })
		ss := make([]string, len(xs))
		for i, x := range xs {
			ss[i] = x.name
		}
		status.SetProgressing(daemonjobv1.ReasonProgressing, "Some jobs are progressing: "+strings.Join(ss, ", "))
	default:
		status.SetPair(true, daemonjobv1.ReasonOK, "All jobs are completed")
	}
	return nil
}
