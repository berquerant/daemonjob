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
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"sigs.k8s.io/yaml"
)

const (
	defaultMaxNormalEvents = 10
	valueNone              = "<none>"
)

// TreeOptions controls `get -o tree` rendering.
type TreeOptions struct {
	Run      string // "latest" | "all" | <run-id>
	ShowRBAC bool
}

// DescribeOptions controls `describe` two-tier rendering.
type DescribeOptions struct {
	Verbose   bool
	Nodes     []string
	Run       string // "latest" | "all" | <run-id>
	AllEvents bool
}

// RenderJSON encodes v as indented JSON.
func RenderJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// RenderYAML encodes v as YAML.
func RenderYAML(w io.Writer, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// RenderTable renders a kubectl-style summary table (or wide table) for a list of inspections.
func RenderTable(w io.Writer, kind ResourceKind, items []*ResourceInspection, allNamespaces, wide bool, now time.Time) error {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	var header []string
	if allNamespaces {
		header = append(header, "NAMESPACE")
	}
	switch kind {
	case KindDaemonJob:
		header = append(header, "NAME", "STATUS", "BROADCAST", "WORKERS(S/R/F/T)", "SUSPEND", "AGE")
	case KindDaemonCronJob:
		header = append(header, "NAME", "SCHEDULE", "SUSPEND", "AVAILABLE", "LAST-RUN", "LAST-WORKERS(S/R/F/T)", "AGE")
	case KindDaemonCronJobSet:
		header = append(header, "NAME", "SCHEDULE", "SUSPEND", "DESIRED/AVAIL", "ACTIVE-JOBS", "FAILED-LATEST", "AGE")
	}
	if wide {
		header = append(header, "NODE-SELECTOR", "CONTAINERS", "IMAGES")
	}
	if _, err := fmt.Fprintln(tw, strings.Join(header, "\t")); err != nil {
		return err
	}

	for _, item := range items {
		var cols []string
		if allNamespaces {
			cols = append(cols, item.Namespace)
		}
		age := formatAge(item.CreationTime, now)
		suspend := formatBoolPtr(item.SpecSummary.Suspend)
		switch kind {
		case KindDaemonJob:
			bStatus := valueNone
			workers := "0/0/0/0"
			if len(item.Runs) > 0 {
				if item.Runs[0].BroadcastJob != nil {
					bStatus = item.Runs[0].BroadcastJob.Status
				}
				workers = formatCounts(item.Runs[0].Counts)
			}
			state := item.StatusSummary.State
			if state == "" {
				state = stateUnknown
			}
			cols = append(cols, item.Name, state, bStatus, workers, suspend, age)
		case KindDaemonCronJob:
			avail := "Unknown"
			if item.StatusSummary.Available != nil {
				avail = fmt.Sprintf("%t", *item.StatusSummary.Available)
			}
			lastRun := valueNone
			lastWorkers := "0/0/0/0"
			if len(item.Runs) > 0 {
				lastRun = formatAge(item.Runs[0].CreationTime, now) + " ago"
				lastWorkers = formatCounts(item.Runs[0].Counts)
			}
			cols = append(cols, item.Name, item.SpecSummary.Schedule, suspend, avail, lastRun, lastWorkers, age)
		case KindDaemonCronJobSet:
			desired, current := int32(0), int32(0)
			if item.StatusSummary.Desired != nil {
				desired = *item.StatusSummary.Desired
			}
			if item.StatusSummary.Current != nil {
				current = *item.StatusSummary.Current
			}
			active := 0
			failedLatest := 0
			for _, ncj := range item.NodeCronJobs {
				active += ncj.CronJob.ActiveJobs
				if len(ncj.Jobs) > 0 && ncj.Jobs[0].Job.Status == jobStatusFailed {
					failedLatest++
				}
			}
			cols = append(cols,
				item.Name,
				item.SpecSummary.Schedule,
				suspend,
				fmt.Sprintf("%d/%d", desired, current),
				fmt.Sprintf("%d", active),
				fmt.Sprintf("%d", failedLatest),
				age,
			)
		}
		if wide {
			cols = append(cols,
				formatMapInline(item.SpecSummary.NodeSelector),
				strings.Join(item.SpecSummary.Containers, ","),
				strings.Join(item.SpecSummary.Images, ","),
			)
		}
		if _, err := fmt.Fprintln(tw, strings.Join(cols, "\t")); err != nil {
			return err
		}
	}
	return tw.Flush()
}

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
	headerStatus := item.StatusSummary.State
	if headerStatus == "" && item.StatusSummary.Available != nil {
		if *item.StatusSummary.Available {
			headerStatus = "Available"
		} else {
			headerStatus = "Degraded"
		}
	}
	if headerStatus == "" {
		headerStatus = stateUnknown
	}

	root := treeLine{
		label: fmt.Sprintf("%s/%s (ns: %s, status: %s, age: %s)", item.Kind, item.Name, item.Namespace, headerStatus, formatAge(item.CreationTime, now)),
	}

	if opts.ShowRBAC && item.RBAC != nil {
		root.children = append(root.children, buildRBACTree(item.RBAC))
	}

	switch item.Kind {
	case KindDaemonJob:
		for _, run := range selectRuns(item.Runs, opts.Run) {
			root.children = append(root.children, buildRunTree(run, now))
		}
	case KindDaemonCronJob:
		bcjLabel := "CronJob (missing)"
		if item.BroadcastCron != nil {
			bcjLabel = fmt.Sprintf("CronJob/%s [broadcast] (schedule: %s, suspend: %t)", item.BroadcastCron.Name, item.BroadcastCron.Schedule, item.BroadcastCron.Suspend)
		}
		bcjNode := treeLine{label: bcjLabel}
		for _, run := range selectRuns(item.Runs, opts.Run) {
			bcjNode.children = append(bcjNode.children, buildRunTree(run, now))
		}
		root.children = append(root.children, bcjNode)
	case KindDaemonCronJobSet:
		for _, ncj := range item.NodeCronJobs {
			nodeLabel := fmt.Sprintf("CronJob/%s [node: %s] (suspend: %t, active: %d)", ncj.CronJob.Name, displayNode(ncj.NodeName), ncj.CronJob.Suspend, ncj.CronJob.ActiveJobs)
			nodeLine := treeLine{label: nodeLabel}
			for _, jw := range selectNodeCronJobs(ncj.Jobs, opts.Run) {
				nodeLine.children = append(nodeLine.children, buildWorkerTree(jw, now))
			}
			root.children = append(root.children, nodeLine)
		}
		for _, run := range selectRuns(item.Runs, opts.Run) {
			runNode := treeLine{
				label: fmt.Sprintf("ManualRun/%s [manual] (%s)", run.ID, formatCountsLabel(run.Counts)),
			}
			for _, ws := range run.Workers {
				runNode.children = append(runNode.children, buildWorkerTree(ws, now))
			}
			root.children = append(root.children, runNode)
		}
	}

	if len(item.Warnings) > 0 {
		warnNode := treeLine{label: fmt.Sprintf("Warnings (%d)", len(item.Warnings))}
		for _, wr := range item.Warnings {
			warnNode.children = append(warnNode.children, treeLine{label: fmt.Sprintf("[%s] %s: %s", wr.Code, wr.Object, wr.Message)})
		}
		root.children = append(root.children, warnNode)
	}

	if _, err := fmt.Fprintln(w, root.label); err != nil {
		return err
	}
	return writeTreeChildren(w, root.children, "")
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
	switch rbac.ClusterRoleBindingAccess {
	case AccessOK:
		if rbac.ClusterRoleBinding != nil {
			node.children = append(node.children, treeLine{
				label: fmt.Sprintf("ClusterRoleBinding/%s -> %s/%s", rbac.ClusterRoleBinding.Name, rbac.ClusterRoleBinding.RoleRef.Kind, rbac.ClusterRoleBinding.RoleRef.Name),
			})
		}
	case AccessForbidden:
		node.children = append(node.children, treeLine{label: "ClusterRoleBinding (unavailable: forbidden)"})
	default:
		node.children = append(node.children, treeLine{label: "ClusterRoleBinding (missing)"})
	}
	return node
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
	label := fmt.Sprintf("Job/%s [%s] (%s, workers: %s, age: %s)", run.ID, strings.Join(tags, ","), status, formatCountsLabel(run.Counts), formatAge(run.CreationTime, now))
	node := treeLine{label: label}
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
	label := fmt.Sprintf("Job/%s [worker, node: %s%s] (%s, age: %s)", ws.Job.Name, displayNode(ws.NodeName), extra, ws.Job.Status, formatAge(ws.Job.CreationTime, now))
	node := treeLine{label: label}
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
		isLast := i == len(children)-1
		connector := "├── "
		nextPrefix := prefix + "│   "
		if isLast {
			connector = "└── "
			nextPrefix = prefix + "    "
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

// RenderDescribe outputs the two-tier diagnostic view including relationship metadata,
// worker summary, auto-expanded abnormal workers (or all target workers under --verbose/--node),
// termination logs, and correlated Kubernetes Events.
func RenderDescribe(w io.Writer, item *ResourceInspection, opts DescribeOptions, now time.Time) error {
	p := func(format string, a ...any) {
		_, _ = fmt.Fprintf(w, format+"\n", a...)
	}

	// 1. Overview & Spec Summary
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

	// 2. Relationship Metadata (CR)
	p("\nRelationship Metadata (CR):")
	writeMetaBlock(w, "  ", item.Metadata)

	// Conditions
	p("\nConditions:")
	if len(item.StatusSummary.Conditions) == 0 {
		p("  %s", valueNone)
	} else {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "  TYPE\tSTATUS\tOBS-GEN\tREASON\tMESSAGE")
		for _, c := range item.StatusSummary.Conditions {
			_, _ = fmt.Fprintf(tw, "  %s\t%s\t%d\t%s\t%s\n", c.Type, c.Status, c.ObservedGeneration, c.Reason, c.Message)
		}
		_ = tw.Flush()
	}

	// 3. RBAC Wiring
	if item.RBAC != nil {
		p("\nRBAC Wiring:")
		if item.RBAC.ServiceAccount != nil {
			p("  ServiceAccount:     %s (uid: %s)", item.RBAC.ServiceAccount.Name, item.RBAC.ServiceAccount.UID)
			writeMetaBlock(w, "    ", item.RBAC.ServiceAccount.Metadata)
		} else {
			p("  ServiceAccount:     <not found>")
		}
		if item.RBAC.RoleBinding != nil {
			rb := item.RBAC.RoleBinding
			p("  RoleBinding:        %s -> %s/%s (uid: %s)", rb.Name, rb.RoleRef.Kind, rb.RoleRef.Name, rb.UID)
			writeMetaBlock(w, "    ", rb.Metadata)
		} else {
			p("  RoleBinding:        <not found>")
		}
		switch item.RBAC.ClusterRoleBindingAccess {
		case AccessOK:
			if item.RBAC.ClusterRoleBinding != nil {
				crb := item.RBAC.ClusterRoleBinding
				p("  ClusterRoleBinding: %s -> %s/%s (uid: %s)", crb.Name, crb.RoleRef.Kind, crb.RoleRef.Name, crb.UID)
				writeMetaBlock(w, "    ", crb.Metadata)
			}
		case AccessForbidden:
			p("  ClusterRoleBinding: unavailable (forbidden)")
		default:
			p("  ClusterRoleBinding: <not found>")
		}
	}

	// 4. Broadcast Layer
	if item.BroadcastCron != nil {
		p("\nBroadcast CronJob:")
		bcj := item.BroadcastCron
		p("  Name:               %s (uid: %s, schedule: %s, suspend: %t, active: %d)", bcj.Name, bcj.UID, bcj.Schedule, bcj.Suspend, bcj.ActiveJobs)
		writeMetaBlock(w, "    ", bcj.Metadata)
	}

	nodeFilter := map[string]struct{}{}
	for _, n := range opts.Nodes {
		nodeFilter[n] = struct{}{}
	}
	shouldExpand := func(nodeName string, abnormal bool) bool {
		if opts.Verbose {
			return true
		}
		if len(nodeFilter) > 0 {
			_, ok := nodeFilter[nodeName]
			return ok
		}
		return abnormal
	}

	// 5. Runs / Workers (Two-tier)
	if item.Kind == KindDaemonCronJobSet {
		renderDescribeCronJobSetWorkers(w, item, opts, shouldExpand, now)
	} else {
		renderDescribeRuns(w, item, opts, shouldExpand, now)
	}

	// 6. Integrity Warnings
	if len(item.Warnings) > 0 {
		p("\nIntegrity Warnings:")
		for _, wr := range item.Warnings {
			p("  [%s] %s: %s", wr.Code, wr.Object, wr.Message)
		}
	}

	// 7. Termination Logs
	p("\nTermination Logs:")
	if len(item.TerminationLogs) == 0 {
		p("  %s", valueNone)
	} else {
		for _, tl := range item.TerminationLogs {
			p("  [%s/%s] %s %s exit=%d message=%q", displayNode(tl.NodeName), tl.PodName, tl.ContainerKind, tl.ContainerName, tl.ExitCode, tl.Message)
		}
	}

	// 8. Events
	p("\nEvents:")
	switch item.EventsStatus {
	case AccessForbidden:
		p("  unavailable (forbidden)")
	case AccessOK:
		renderEvents(w, item.Events, opts.AllEvents, now)
	default:
		p("  %s", valueNone)
	}
	return nil
}

func renderDescribeRuns(w io.Writer, item *ResourceInspection, opts DescribeOptions, shouldExpand func(string, bool) bool, now time.Time) {
	runs := selectRuns(item.Runs, opts.Run)
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format+"\n", a...) }

	if len(runs) == 0 {
		p("\nRuns:\n  %s", valueNone)
		return
	}
	for _, run := range runs {
		title := "Run: " + run.ID
		if run.Manual {
			title += " [manual-run=" + run.ManualRunID + "]"
		}
		p("\n%s (workers: %s)", title, formatCountsLabel(run.Counts))
		if run.BroadcastJob != nil {
			bj := run.BroadcastJob
			p("  Broadcast Job: %s (uid: %s, status: %s, age: %s)", bj.Name, bj.UID, bj.Status, formatAge(bj.CreationTime, now))
			writeMetaBlock(w, "    ", bj.Metadata)
		}
		if len(run.BroadcastPod) > 0 {
			for _, bp := range run.BroadcastPod {
				p("  Broadcast Pod: %s (phase: %s, ready: %s, restarts: %d, node: %s)", bp.Name, bp.Phase, bp.Ready, bp.Restarts, displayNode(bp.NodeName))
			}
		}

		p("  Workers Summary:")
		if len(run.Workers) == 0 {
			p("    %s", valueNone)
			continue
		}
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "    NODE\tJOB\tSTATUS\tPOD\tRESTARTS\tAGE\tNOTE")
		for _, ws := range run.Workers {
			podName := valueNone
			restarts := "0"
			if len(ws.Pods) > 0 {
				podName = ws.Pods[0].Name
				restarts = fmt.Sprintf("%d", ws.Pods[0].Restarts)
			}
			var notes []string
			if ws.Job.Metadata.LabelNodeTruncated {
				notes = append(notes, "label-node="+ws.Job.Metadata.LabelNodeValue)
			}
			if ws.Abnormal {
				notes = append(notes, strings.Join(ws.AbnormalReasons, ","))
			}
			_, _ = fmt.Fprintf(tw, "    %s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				displayNode(ws.NodeName), ws.Job.Name, ws.Job.Status, podName, restarts,
				formatAge(ws.Job.CreationTime, now), strings.Join(notes, "; "))
		}
		_ = tw.Flush()

		var expanded []WorkerSummary
		for _, ws := range run.Workers {
			if shouldExpand(ws.NodeName, ws.Abnormal) {
				expanded = append(expanded, ws)
			}
		}
		if len(expanded) > 0 {
			p("  Expanded Worker Details:")
			for _, ws := range expanded {
				writeExpandedWorker(w, "    ", ws)
			}
		}
	}
}

func renderDescribeCronJobSetWorkers(w io.Writer, item *ResourceInspection, opts DescribeOptions, shouldExpand func(string, bool) bool, now time.Time) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format+"\n", a...) }

	p("\nPer-Node CronJobs Summary:")
	if len(item.NodeCronJobs) == 0 {
		p("  %s", valueNone)
	} else {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "  NODE\tCRONJOB\tSUSPEND\tACTIVE\tLATEST-JOB\tSTATUS\tAGE\tNOTE")
		for _, ncj := range item.NodeCronJobs {
			latestJob := valueNone
			latestStatus := valueNone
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

		for _, ncj := range item.NodeCronJobs {
			if shouldExpand(ncj.NodeName, ncj.Abnormal) {
				p("  Expanded Node Detail (%s / CronJob/%s):", displayNode(ncj.NodeName), ncj.CronJob.Name)
				writeMetaBlock(w, "    ", ncj.CronJob.Metadata)
				for _, jw := range selectNodeCronJobs(ncj.Jobs, opts.Run) {
					writeExpandedWorker(w, "    ", jw)
				}
			}
		}
	}

	runs := selectRuns(item.Runs, opts.Run)
	if len(runs) > 0 {
		for _, run := range runs {
			p("\nManual Run: %s (workers: %s)", run.ID, formatCountsLabel(run.Counts))
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "  NODE\tJOB\tSTATUS\tPOD\tAGE\tNOTE")
			for _, ws := range run.Workers {
				podName := valueNone
				if len(ws.Pods) > 0 {
					podName = ws.Pods[0].Name
				}
				note := ""
				if ws.Abnormal {
					note = strings.Join(ws.AbnormalReasons, ",")
				}
				_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n",
					displayNode(ws.NodeName), ws.Job.Name, ws.Job.Status, podName,
					formatAge(ws.Job.CreationTime, now), note)
			}
			_ = tw.Flush()
			for _, ws := range run.Workers {
				if shouldExpand(ws.NodeName, ws.Abnormal) {
					writeExpandedWorker(w, "    ", ws)
				}
			}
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
	filtered := events
	omitted := 0
	if !allEvents {
		var warnings, normals []EventEntry
		for _, ev := range events {
			if ev.Type == "Warning" {
				warnings = append(warnings, ev)
			} else {
				normals = append(normals, ev)
			}
		}
		if len(normals) > defaultMaxNormalEvents {
			omitted = len(normals) - defaultMaxNormalEvents
			normals = normals[omitted:]
		}
		filtered = slices.Concat(warnings, normals)
		sort.Slice(filtered, func(i, j int) bool {
			return filtered[i].LastTimestamp.Before(&filtered[j].LastTimestamp)
		})
	}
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

func selectRuns(runs []RunInspection, runSelector string) []RunInspection {
	if len(runs) == 0 {
		return nil
	}
	switch strings.TrimSpace(runSelector) {
	case "", runSelectorLatest:
		return runs[:1]
	case runSelectorAll:
		return runs
	default:
		for _, r := range runs {
			if r.ID == runSelector || r.ManualRunID == runSelector {
				return []RunInspection{r}
			}
		}
		return nil
	}
}

func selectNodeCronJobs(jobs []WorkerSummary, runSelector string) []WorkerSummary {
	if len(jobs) == 0 {
		return nil
	}
	switch strings.TrimSpace(runSelector) {
	case "", runSelectorLatest:
		return jobs[:1]
	case runSelectorAll:
		return jobs
	default:
		var out []WorkerSummary
		for _, j := range jobs {
			if j.Job.Name == runSelector || j.Job.ManualRunID == runSelector {
				out = append(out, j)
			}
		}
		return out
	}
}

func formatAge(ts metav1.Time, now time.Time) string {
	if ts.IsZero() {
		return valueNone
	}
	if now.IsZero() {
		now = time.Now()
	}
	return duration.HumanDuration(now.Sub(ts.Time))
}

func formatBoolPtr(b *bool) string {
	if b == nil {
		return "false"
	}
	return fmt.Sprintf("%t", *b)
}

func formatCounts(c WorkerCounts) string {
	active := c.Running + c.Pending
	return fmt.Sprintf("%d/%d/%d/%d", c.Succeeded, active, c.Failed, c.Total)
}

func formatCountsLabel(c WorkerCounts) string {
	return fmt.Sprintf("S:%d R:%d P:%d F:%d T:%d", c.Succeeded, c.Running, c.Pending, c.Failed, c.Total)
}

func displayNode(n string) string {
	if n == "" {
		return valueNone
	}
	return n
}

func formatMapInline(m map[string]string) string {
	if len(m) == 0 {
		return valueNone
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, m[k]))
	}
	return strings.Join(parts, ",")
}

func formatMapBlock(m map[string]string, indent string) string {
	if len(m) == 0 {
		return valueNone
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('\n')
			b.WriteString(indent)
		}
		_, _ = fmt.Fprintf(&b, "%s=%s", k, m[k])
	}
	return b.String()
}
