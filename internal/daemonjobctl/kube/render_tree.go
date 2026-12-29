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

package kube

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// RenderTree renders hierarchical relationship trees for one or more inspections.
func RenderTree(w io.Writer, items []*ResourceInspection, opts TreeOptions, now time.Time) error {
	for i, item := range items {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return err
			}
		}
		if err := renderSingleTree(w, item, opts, now); err != nil {
			return err
		}
	}
	return nil
}

type treeLine struct {
	label    string
	children []treeLine
}

func renderSingleTree(w io.Writer, item *ResourceInspection, opts TreeOptions, now time.Time) error {
	root := treeLine{
		label: fmt.Sprintf("%s/%s (ns: %s, status: %s, age: %s)", item.Kind, item.Name, item.Namespace, treeHeaderStatus(item), formatAge(item.CreationTime, now)),
	}
	if opts.ShowRBAC && item.RBAC != nil {
		root.children = append(root.children, buildRBACTree(item.RBAC))
	}
	root.children = append(root.children, buildKindTreeChildren(item, opts, now)...)
	if len(item.Warnings) > 0 {
		root.children = append(root.children, buildWarningsTree(item.Warnings))
	}
	if _, err := fmt.Fprintln(w, root.label); err != nil {
		return err
	}
	return writeTreeChildren(w, root.children, "")
}

func treeHeaderStatus(item *ResourceInspection) string {
	if item.StatusSummary.State != "" {
		return item.StatusSummary.State
	}
	if item.StatusSummary.Available != nil {
		if *item.StatusSummary.Available {
			return "Available"
		}
		return "Degraded"
	}
	return stateUnknown
}

func buildKindTreeChildren(item *ResourceInspection, opts TreeOptions, now time.Time) []treeLine {
	switch item.Kind {
	case KindDaemonJob:
		runs := selectRuns(item.Runs, opts.Run)
		out := make([]treeLine, 0, len(runs))
		for _, run := range runs {
			out = append(out, buildRunTree(run, now))
		}
		return out
	case KindDaemonCronJob:
		bcjLabel := "CronJob (missing)"
		if item.BroadcastCron != nil {
			bcjLabel = fmt.Sprintf("CronJob/%s [broadcast] (schedule: %s, suspend: %t)", item.BroadcastCron.Name, item.BroadcastCron.Schedule, item.BroadcastCron.Suspend)
		}
		bcjNode := treeLine{label: bcjLabel}
		for _, run := range selectRuns(item.Runs, opts.Run) {
			bcjNode.children = append(bcjNode.children, buildRunTree(run, now))
		}
		return []treeLine{bcjNode}
	case KindDaemonCronJobSet:
		return buildCronJobSetTreeChildren(item, opts, now)
	default:
		return nil
	}
}

func buildCronJobSetTreeChildren(item *ResourceInspection, opts TreeOptions, now time.Time) []treeLine {
	runs := selectRuns(item.Runs, opts.Run)
	out := make([]treeLine, 0, len(item.NodeCronJobs)+len(runs))
	for _, ncj := range item.NodeCronJobs {
		nodeLabel := fmt.Sprintf("CronJob/%s [node: %s] (suspend: %t, active: %d)", ncj.CronJob.Name, displayNode(ncj.NodeName), ncj.CronJob.Suspend, ncj.CronJob.ActiveJobs)
		nodeLine := treeLine{label: nodeLabel}
		for _, jw := range selectNodeCronJobs(ncj.Jobs, opts.Run) {
			nodeLine.children = append(nodeLine.children, buildWorkerTree(jw, now))
		}
		out = append(out, nodeLine)
	}
	for _, run := range runs {
		runNode := treeLine{label: fmt.Sprintf("ManualRun/%s [manual] (%s)", run.ID, formatCountsLabel(run.Counts))}
		for _, ws := range run.Workers {
			runNode.children = append(runNode.children, buildWorkerTree(ws, now))
		}
		out = append(out, runNode)
	}
	return out
}

func buildWarningsTree(warnings []IntegrityWarning) treeLine {
	node := treeLine{label: fmt.Sprintf("Warnings (%d)", len(warnings))}
	for _, wr := range warnings {
		node.children = append(node.children, treeLine{label: fmt.Sprintf("[%s] %s: %s", wr.Code, wr.Object, wr.Message)})
	}
	return node
}

func buildRBACTree(rbac *RBACWiring) treeLine {
	node := treeLine{label: "RBAC"}
	if rbac.ServiceAccount != nil {
		node.children = append(node.children, treeLine{label: "ServiceAccount/" + rbac.ServiceAccount.Name})
	} else {
		node.children = append(node.children, treeLine{label: "ServiceAccount (missing)"})
	}
	if rbac.RoleBinding != nil {
		node.children = append(node.children, treeLine{
			label: fmt.Sprintf("RoleBinding/%s -> %s/%s", rbac.RoleBinding.Name, rbac.RoleBinding.RoleRef.Kind, rbac.RoleBinding.RoleRef.Name),
		})
	} else {
		node.children = append(node.children, treeLine{label: "RoleBinding (missing)"})
	}
	node.children = append(node.children, buildCRBTreeLine(rbac))
	return node
}

func buildCRBTreeLine(rbac *RBACWiring) treeLine {
	switch rbac.ClusterRoleBindingAccess {
	case AccessOK:
		if rbac.ClusterRoleBinding != nil {
			return treeLine{label: fmt.Sprintf("ClusterRoleBinding/%s -> %s/%s", rbac.ClusterRoleBinding.Name, rbac.ClusterRoleBinding.RoleRef.Kind, rbac.ClusterRoleBinding.RoleRef.Name)}
		}
	case AccessForbidden:
		return treeLine{label: "ClusterRoleBinding (unavailable: forbidden)"}
	}
	return treeLine{label: "ClusterRoleBinding (missing)"}
}

func buildRunTree(run RunInspection, now time.Time) treeLine {
	var tags []string
	if run.BroadcastJob != nil {
		tags = append(tags, "broadcast")
	}
	if run.Manual {
		tags = append(tags, "manual-run="+run.ManualRunID)
	}
	status := stateUnknown
	if run.BroadcastJob != nil {
		status = run.BroadcastJob.Status
	}
	node := treeLine{label: fmt.Sprintf("Job/%s [%s] (%s, workers: %s, age: %s)", run.ID, strings.Join(tags, ","), status, formatCountsLabel(run.Counts), formatAge(run.CreationTime, now))}
	for _, bp := range run.BroadcastPod {
		node.children = append(node.children, treeLine{label: formatPodTreeLabel(bp)})
	}
	for _, ws := range run.Workers {
		node.children = append(node.children, buildWorkerTree(ws, now))
	}
	return node
}

func buildWorkerTree(ws WorkerSummary, now time.Time) treeLine {
	extra := ""
	if ws.Job.Manual {
		extra = ", manual"
	}
	if ws.Job.Metadata.LabelNodeTruncated {
		extra += ", label-truncated"
	}
	node := treeLine{label: fmt.Sprintf("Job/%s [worker, node: %s%s] (%s, age: %s)", ws.Job.Name, displayNode(ws.NodeName), extra, ws.Job.Status, formatAge(ws.Job.CreationTime, now))}
	for _, p := range ws.Pods {
		node.children = append(node.children, treeLine{label: formatPodTreeLabel(p)})
	}
	return node
}

func formatPodTreeLabel(p PodSummary) string {
	status := string(p.Phase)
	if p.Reason != "" {
		status = p.Reason
	}
	return fmt.Sprintf("Pod/%s (%s, ready: %s, restarts: %d)", p.Name, status, p.Ready, p.Restarts)
}

func writeTreeChildren(w io.Writer, children []treeLine, prefix string) error {
	for i, ch := range children {
		connector, nextPrefix := "├── ", prefix+"│   "
		if i == len(children)-1 {
			connector, nextPrefix = "└── ", prefix+"    "
		}
		if _, err := fmt.Fprintf(w, "%s%s%s\n", prefix, connector, ch.label); err != nil {
			return err
		}
		if len(ch.children) > 0 {
			if err := writeTreeChildren(w, ch.children, nextPrefix); err != nil {
				return err
			}
		}
	}
	return nil
}
