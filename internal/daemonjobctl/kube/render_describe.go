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
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// RenderDescribe outputs the two-tier diagnostic view including relationship metadata,
// worker summary, auto-expanded abnormal workers (or all target workers under --verbose/--node),
// termination logs, and correlated Kubernetes Events.
func RenderDescribe(w io.Writer, item *ResourceInspection, opts DescribeOptions, now time.Time) error {
	writeDescribeOverview(w, item, now)
	_, _ = fmt.Fprintln(w, "\nRelationship Metadata (CR):")
	writeMetaBlock(w, "  ", item.Metadata)
	writeDescribeConditions(w, item.StatusSummary.Conditions)
	if item.RBAC != nil {
		writeDescribeRBAC(w, item.RBAC)
	}
	if item.BroadcastCron != nil {
		_, _ = fmt.Fprintln(w, "\nBroadcast CronJob:")
		bcj := item.BroadcastCron
		_, _ = fmt.Fprintf(w, "  Name:               %s (uid: %s, schedule: %s, suspend: %t, active: %d)\n", bcj.Name, bcj.UID, bcj.Schedule, bcj.Suspend, bcj.ActiveJobs)
		writeMetaBlock(w, "    ", bcj.Metadata)
	}

	shouldExpand := makeExpandPredicate(opts)
	if item.Kind == KindDaemonCronJobSet {
		renderDescribeCronJobSetWorkers(w, item, opts, shouldExpand, now)
	} else {
		renderDescribeRuns(w, item, opts, shouldExpand, now)
	}

	writeDescribeWarningsAndLogs(w, item)
	writeDescribeEventsSection(w, item, opts.AllEvents, now)
	return nil
}

func makeExpandPredicate(opts DescribeOptions) func(string, bool) bool {
	nodeFilter := map[string]struct{}{}
	for _, n := range opts.Nodes {
		nodeFilter[n] = struct{}{}
	}
	return func(nodeName string, abnormal bool) bool {
		if opts.Verbose {
			return true
		}
		if len(nodeFilter) > 0 {
			_, ok := nodeFilter[nodeName]
			return ok
		}
		return abnormal
	}
}

func writeDescribeOverview(w io.Writer, item *ResourceInspection, now time.Time) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format+"\n", a...) }
	p("Name:               %s", item.Name)
	p("Namespace:          %s", item.Namespace)
	p("Kind:               %s", item.Kind)
	p("UID:                %s", item.UID)
	p("Generation:         %d", item.Generation)
	p("Age:                %s", formatAge(item.CreationTime, now))
	p("NodeSelector:       %s", formatMapInline(item.SpecSummary.NodeSelector))
	if item.SpecSummary.Schedule != "" {
		tz := item.SpecSummary.TimeZone
		if tz == "" {
			tz = "<default>"
		}
		p("Schedule:           %s (timeZone: %s)", item.SpecSummary.Schedule, tz)
	}
	p("Suspend:            %s", formatBoolPtr(item.SpecSummary.Suspend))
	p("Containers:         %s", strings.Join(item.SpecSummary.Containers, ", "))
	p("Images:             %s", strings.Join(item.SpecSummary.Images, ", "))
	if item.StatusSummary.State != "" {
		p("Status State:       %s", item.StatusSummary.State)
	}
	if item.StatusSummary.Desired != nil && item.StatusSummary.Current != nil {
		p("Desired/Available:  %d/%d", *item.StatusSummary.Desired, *item.StatusSummary.Current)
	}
}

func writeDescribeConditions(w io.Writer, conds []ConditionSummary) {
	_, _ = fmt.Fprintln(w, "\nConditions:")
	if len(conds) == 0 {
		_, _ = fmt.Fprintf(w, "  %s\n", valueNone)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  TYPE\tSTATUS\tOBS-GEN\tREASON\tMESSAGE")
	for _, c := range conds {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%d\t%s\t%s\n", c.Type, c.Status, c.ObservedGeneration, c.Reason, c.Message)
	}
	_ = tw.Flush()
}

func writeDescribeRBAC(w io.Writer, rbac *RBACWiring) {
	_, _ = fmt.Fprintln(w, "\nRBAC Wiring:")
	if rbac.ServiceAccount != nil {
		_, _ = fmt.Fprintf(w, "  ServiceAccount:     %s (uid: %s)\n", rbac.ServiceAccount.Name, rbac.ServiceAccount.UID)
		writeMetaBlock(w, "    ", rbac.ServiceAccount.Metadata)
	} else {
		_, _ = fmt.Fprintln(w, "  ServiceAccount:     <not found>")
	}
	if rbac.RoleBinding != nil {
		rb := rbac.RoleBinding
		_, _ = fmt.Fprintf(w, "  RoleBinding:        %s -> %s/%s (uid: %s)\n", rb.Name, rb.RoleRef.Kind, rb.RoleRef.Name, rb.UID)
		writeMetaBlock(w, "    ", rb.Metadata)
	} else {
		_, _ = fmt.Fprintln(w, "  RoleBinding:        <not found>")
	}
	switch rbac.ClusterRoleBindingAccess {
	case AccessOK:
		if rbac.ClusterRoleBinding != nil {
			crb := rbac.ClusterRoleBinding
			_, _ = fmt.Fprintf(w, "  ClusterRoleBinding: %s -> %s/%s (uid: %s)\n", crb.Name, crb.RoleRef.Kind, crb.RoleRef.Name, crb.UID)
			writeMetaBlock(w, "    ", crb.Metadata)
		}
	case AccessForbidden:
		_, _ = fmt.Fprintln(w, "  ClusterRoleBinding: unavailable (forbidden)")
	default:
		_, _ = fmt.Fprintln(w, "  ClusterRoleBinding: <not found>")
	}
}

func writeDescribeWarningsAndLogs(w io.Writer, item *ResourceInspection) {
	if len(item.Warnings) > 0 {
		_, _ = fmt.Fprintln(w, "\nIntegrity Warnings:")
		for _, wr := range item.Warnings {
			_, _ = fmt.Fprintf(w, "  [%s] %s: %s\n", wr.Code, wr.Object, wr.Message)
		}
	}
	_, _ = fmt.Fprintln(w, "\nTermination Logs:")
	if len(item.TerminationLogs) == 0 {
		_, _ = fmt.Fprintf(w, "  %s\n", valueNone)
		return
	}
	for _, tl := range item.TerminationLogs {
		_, _ = fmt.Fprintf(w, "  [%s/%s] %s %s exit=%d message=%q\n", displayNode(tl.NodeName), tl.PodName, tl.ContainerKind, tl.ContainerName, tl.ExitCode, tl.Message)
	}
}

func writeDescribeEventsSection(w io.Writer, item *ResourceInspection, allEvents bool, now time.Time) {
	_, _ = fmt.Fprintln(w, "\nEvents:")
	switch item.EventsStatus {
	case AccessForbidden:
		_, _ = fmt.Fprintln(w, "  unavailable (forbidden)")
	case AccessOK:
		renderEvents(w, item.Events, allEvents, now)
	default:
		_, _ = fmt.Fprintf(w, "  %s\n", valueNone)
	}
}

func renderDescribeRuns(w io.Writer, item *ResourceInspection, opts DescribeOptions, shouldExpand func(string, bool) bool, now time.Time) {
	runs := selectRuns(item.Runs, opts.Run)
	if len(runs) == 0 {
		_, _ = fmt.Fprintf(w, "\nRuns:\n  %s\n", valueNone)
		return
	}
	for _, run := range runs {
		renderSingleDescribeRun(w, run, shouldExpand, now)
	}
}

func renderSingleDescribeRun(w io.Writer, run RunInspection, shouldExpand func(string, bool) bool, now time.Time) {
	title := "Run: " + run.ID
	if run.Manual {
		title += " [manual-run=" + run.ManualRunID + "]"
	}
	_, _ = fmt.Fprintf(w, "\n%s (workers: %s)\n", title, formatCountsLabel(run.Counts))
	if run.BroadcastJob != nil {
		bj := run.BroadcastJob
		_, _ = fmt.Fprintf(w, "  Broadcast Job: %s (uid: %s, status: %s, age: %s)\n", bj.Name, bj.UID, bj.Status, formatAge(bj.CreationTime, now))
		writeMetaBlock(w, "    ", bj.Metadata)
	}
	for _, bp := range run.BroadcastPod {
		_, _ = fmt.Fprintf(w, "  Broadcast Pod: %s (phase: %s, ready: %s, restarts: %d, node: %s)\n", bp.Name, bp.Phase, bp.Ready, bp.Restarts, displayNode(bp.NodeName))
	}
	_, _ = fmt.Fprintln(w, "  Workers Summary:")
	if len(run.Workers) == 0 {
		_, _ = fmt.Fprintf(w, "    %s\n", valueNone)
		return
	}
	writeWorkersSummaryTable(w, "    ", run.Workers, now)
	writeExpandedWorkers(w, "    ", run.Workers, shouldExpand)
}

func writeWorkersSummaryTable(w io.Writer, indent string, workers []WorkerSummary, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintf(tw, "%sNODE\tJOB\tSTATUS\tPOD\tRESTARTS\tAGE\tNOTE\n", indent)
	for _, ws := range workers {
		podName, restarts := valueNone, "0"
		if len(ws.Pods) > 0 {
			podName = ws.Pods[0].Name
			restarts = fmt.Sprintf("%d", ws.Pods[0].Restarts)
		}
		notes := formatWorkerNotes(ws)
		_, _ = fmt.Fprintf(tw, "%s%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			indent, displayNode(ws.NodeName), ws.Job.Name, ws.Job.Status, podName, restarts,
			formatAge(ws.Job.CreationTime, now), notes)
	}
	_ = tw.Flush()
}

func formatWorkerNotes(ws WorkerSummary) string {
	var notes []string
	if ws.Job.Metadata.LabelNodeTruncated {
		notes = append(notes, "label-node="+ws.Job.Metadata.LabelNodeValue)
	}
	if ws.Abnormal {
		notes = append(notes, strings.Join(ws.AbnormalReasons, ","))
	}
	return strings.Join(notes, "; ")
}

func writeExpandedWorkers(w io.Writer, indent string, workers []WorkerSummary, shouldExpand func(string, bool) bool) {
	var expanded []WorkerSummary
	for _, ws := range workers {
		if shouldExpand(ws.NodeName, ws.Abnormal) {
			expanded = append(expanded, ws)
		}
	}
	if len(expanded) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "  Expanded Worker Details:")
	for _, ws := range expanded {
		writeExpandedWorker(w, indent, ws)
	}
}

func renderDescribeCronJobSetWorkers(w io.Writer, item *ResourceInspection, opts DescribeOptions, shouldExpand func(string, bool) bool, now time.Time) {
	_, _ = fmt.Fprintln(w, "\nPer-Node CronJobs Summary:")
	if len(item.NodeCronJobs) == 0 {
		_, _ = fmt.Fprintf(w, "  %s\n", valueNone)
	} else {
		writeCronJobSetTable(w, item.NodeCronJobs, now)
		for _, ncj := range item.NodeCronJobs {
			if shouldExpand(ncj.NodeName, ncj.Abnormal) {
				_, _ = fmt.Fprintf(w, "  Expanded Node Detail (%s / CronJob/%s):\n", displayNode(ncj.NodeName), ncj.CronJob.Name)
				writeMetaBlock(w, "    ", ncj.CronJob.Metadata)
				for _, jw := range selectNodeCronJobs(ncj.Jobs, opts.Run) {
					writeExpandedWorker(w, "    ", jw)
				}
			}
		}
	}
	for _, run := range selectRuns(item.Runs, opts.Run) {
		renderManualRunDescribe(w, run, shouldExpand, now)
	}
}

func writeCronJobSetTable(w io.Writer, nodeCronJobs []NodeCronJobSummary, now time.Time) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  NODE\tCRONJOB\tSUSPEND\tACTIVE\tLATEST-JOB\tSTATUS\tAGE\tNOTE")
	for _, ncj := range nodeCronJobs {
		latestJob, latestStatus := valueNone, valueNone
		if len(ncj.Jobs) > 0 {
			latestJob = ncj.Jobs[0].Job.Name
			latestStatus = ncj.Jobs[0].Job.Status
		}
		var notes []string
		if ncj.CronJob.Metadata.LabelNodeTruncated {
			notes = append(notes, "label-node="+ncj.CronJob.Metadata.LabelNodeValue)
		}
		if ncj.Abnormal {
			notes = append(notes, strings.Join(ncj.AbnormalReasons, ","))
		}
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%t\t%d\t%s\t%s\t%s\t%s\n",
			displayNode(ncj.NodeName), ncj.CronJob.Name, ncj.CronJob.Suspend, ncj.CronJob.ActiveJobs,
			latestJob, latestStatus, formatAge(ncj.CronJob.CreationTime, now), strings.Join(notes, "; "))
	}
	_ = tw.Flush()
}

func renderManualRunDescribe(w io.Writer, run RunInspection, shouldExpand func(string, bool) bool, now time.Time) {
	_, _ = fmt.Fprintf(w, "\nManual Run: %s (workers: %s)\n", run.ID, formatCountsLabel(run.Counts))
	writeWorkersSummaryTable(w, "  ", run.Workers, now)
	for _, ws := range run.Workers {
		if shouldExpand(ws.NodeName, ws.Abnormal) {
			writeExpandedWorker(w, "    ", ws)
		}
	}
}

func writeExpandedWorker(w io.Writer, indent string, ws WorkerSummary) {
	_, _ = fmt.Fprintf(w, "%sJob/%s (node: %s, status: %s, uid: %s)\n", indent, ws.Job.Name, displayNode(ws.NodeName), ws.Job.Status, ws.Job.UID)
	writeMetaBlock(w, indent+"  ", ws.Job.Metadata)
	for _, pod := range ws.Pods {
		_, _ = fmt.Fprintf(w, "%s  Pod/%s (phase: %s, reason: %s, ready: %s, restarts: %d, spec.nodeName: %s)\n",
			indent, pod.Name, pod.Phase, pod.Reason, pod.Ready, pod.Restarts, displayNode(pod.NodeName))
		writeMetaBlock(w, indent+"    ", pod.Metadata)
	}
}

func writeMetaBlock(w io.Writer, indent string, m ObjectRelationshipMeta) {
	_, _ = fmt.Fprintf(w, "%sLabels:             %s\n", indent, formatMapBlock(m.Labels, indent+"  "))
	_, _ = fmt.Fprintf(w, "%sAnnotations:        %s\n", indent, formatMapBlock(m.Annotations, indent+"  "))
	if len(m.Finalizers) > 0 {
		_, _ = fmt.Fprintf(w, "%sFinalizers:         %s\n", indent, strings.Join(m.Finalizers, ", "))
	}
	if len(m.OwnerReferences) > 0 {
		parts := make([]string, 0, len(m.OwnerReferences))
		for _, o := range m.OwnerReferences {
			parts = append(parts, fmt.Sprintf("%s/%s (uid: %s, controller: %t)", o.Kind, o.Name, o.UID, o.Controller))
		}
		_, _ = fmt.Fprintf(w, "%sOwnerReferences:    %s\n", indent, strings.Join(parts, "; "))
	}
	if m.NodeAffinityPin != "" {
		_, _ = fmt.Fprintf(w, "%sNodeAffinityPin:    %s\n", indent, m.NodeAffinityPin)
	}
	if m.LabelNodeTruncated {
		_, _ = fmt.Fprintf(w, "%sNodeLabelTruncated: true (label value: %s)\n", indent, m.LabelNodeValue)
	}
	if m.ControllerUID != "" {
		_, _ = fmt.Fprintf(w, "%sControllerUID:      %s\n", indent, m.ControllerUID)
	}
}

func renderEvents(w io.Writer, events []EventEntry, allEvents bool, now time.Time) {
	if len(events) == 0 {
		_, _ = fmt.Fprintf(w, "  %s\n", valueNone)
		return
	}
	filtered, omitted := filterEvents(events, allEvents)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  LAST SEEN\tTYPE\tREASON\tOBJECT\tNODE\tMESSAGE")
	for _, ev := range filtered {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s/%s\t%s\t%s\n",
			formatAge(ev.LastTimestamp, now), ev.Type, ev.Reason, ev.ObjectKind, ev.ObjectName, displayNode(ev.NodeName), ev.Message)
	}
	_ = tw.Flush()
	if omitted > 0 {
		_, _ = fmt.Fprintf(w, "  ... (%d earlier Normal events omitted; pass --all-events to show all)\n", omitted)
	}
}

func filterEvents(events []EventEntry, allEvents bool) ([]EventEntry, int) {
	if allEvents {
		return events, 0
	}
	var warnings, normals []EventEntry
	for _, ev := range events {
		if ev.Type == "Warning" {
			warnings = append(warnings, ev)
		} else {
			normals = append(normals, ev)
		}
	}
	var omitted int
	if len(normals) > defaultMaxNormalEvents {
		omitted = len(normals) - defaultMaxNormalEvents
		normals = normals[omitted:]
	}
	filtered := slices.Concat(warnings, normals)
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].LastTimestamp.Before(&filtered[j].LastTimestamp)
	})
	return filtered, omitted
}
