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
	if _, err := fmt.Fprintln(tw, strings.Join(tableHeader(kind, allNamespaces, wide), "\t")); err != nil {
		return err
	}
	for _, item := range items {
		cols := tableRow(kind, item, allNamespaces, wide, now)
		if _, err := fmt.Fprintln(tw, strings.Join(cols, "\t")); err != nil {
			return err
		}
	}
	return tw.Flush()
}

func tableHeader(kind ResourceKind, allNamespaces, wide bool) []string {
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
	return header
}

func tableRow(kind ResourceKind, item *ResourceInspection, allNamespaces, wide bool, now time.Time) []string {
	var cols []string
	if allNamespaces {
		cols = append(cols, item.Namespace)
	}
	switch kind {
	case KindDaemonJob:
		cols = append(cols, daemonJobRow(item, now)...)
	case KindDaemonCronJob:
		cols = append(cols, daemonCronJobRow(item, now)...)
	case KindDaemonCronJobSet:
		cols = append(cols, daemonCronJobSetRow(item, now)...)
	}
	if wide {
		cols = append(cols,
			formatMapInline(item.SpecSummary.NodeSelector),
			strings.Join(item.SpecSummary.Containers, ","),
			strings.Join(item.SpecSummary.Images, ","),
		)
	}
	return cols
}

func daemonJobRow(item *ResourceInspection, now time.Time) []string {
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
	return []string{item.Name, state, bStatus, workers, formatBoolPtr(item.SpecSummary.Suspend), formatAge(item.CreationTime, now)}
}

func daemonCronJobRow(item *ResourceInspection, now time.Time) []string {
	avail := stateUnknown
	if item.StatusSummary.Available != nil {
		avail = fmt.Sprintf("%t", *item.StatusSummary.Available)
	}
	lastRun := valueNone
	lastWorkers := "0/0/0/0"
	if len(item.Runs) > 0 {
		lastRun = formatAge(item.Runs[0].CreationTime, now) + " ago"
		lastWorkers = formatCounts(item.Runs[0].Counts)
	}
	return []string{item.Name, item.SpecSummary.Schedule, formatBoolPtr(item.SpecSummary.Suspend), avail, lastRun, lastWorkers, formatAge(item.CreationTime, now)}
}

func daemonCronJobSetRow(item *ResourceInspection, now time.Time) []string {
	var desired, current int32
	if item.StatusSummary.Desired != nil {
		desired = *item.StatusSummary.Desired
	}
	if item.StatusSummary.Current != nil {
		current = *item.StatusSummary.Current
	}
	var active, failedLatest int
	for _, ncj := range item.NodeCronJobs {
		active += ncj.CronJob.ActiveJobs
		if len(ncj.Jobs) > 0 && ncj.Jobs[0].Job.Status == jobStatusFailed {
			failedLatest++
		}
	}
	return []string{
		item.Name, item.SpecSummary.Schedule, formatBoolPtr(item.SpecSummary.Suspend),
		fmt.Sprintf("%d/%d", desired, current), fmt.Sprintf("%d", active), fmt.Sprintf("%d", failedLatest),
		formatAge(item.CreationTime, now),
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
	return fmt.Sprintf("%d/%d/%d/%d", c.Succeeded, c.Running+c.Pending, c.Failed, c.Total)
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
