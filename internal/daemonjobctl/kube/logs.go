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
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/berquerant/daemonjob/internal/controller"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// DefaultMaxLogRequests matches kubectl's conservative concurrency limit for multi-pod logs.
	DefaultMaxLogRequests = 20
	// DefaultPodRunningTimeout matches kubectl logs' default pod startup wait.
	DefaultPodRunningTimeout = 20 * time.Second
	defaultLogPollInterval   = 500 * time.Millisecond
)

// LogOptions configures multi-pod log retrieval and streaming.
type LogOptions struct {
	Role              string // worker | broadcast | all
	Nodes             []string
	Run               string // latest | <run-id>
	AllRuns           bool
	Container         string
	AllContainers     bool
	Follow            bool
	Previous          bool
	TailLines         int64 // < 0 means unset
	Since             time.Duration
	Timestamps        bool
	Prefix            bool
	MaxLogRequests    int
	PodRunningTimeout time.Duration
	PollInterval      time.Duration
}

type logTarget struct {
	namespace string
	podName   string
	nodeName  string
	role      string
	container string
	phase     corev1.PodPhase
	ready     bool // true when container log stream can be opened
}

// StreamLogs resolves matching Pods for ref, waits up to PodRunningTimeout under Follow when
// Pods have not yet appeared or started (e.g. during broadcast execution), and streams logs
// with optional prefixes until all streams reach EOF or ctx is canceled.
func StreamLogs(ctx context.Context, clients *Clients, ref ResourceRef, namespace string, opts LogOptions, out, errOut io.Writer) error {
	if opts.Role == "" {
		opts.Role = controller.DaemonJobLabelRoleWorker
	}
	switch opts.Role {
	case controller.DaemonJobLabelRoleWorker, controller.DaemonJobLabelRoleBroadcast, runSelectorAll:
	default:
		return fmt.Errorf("invalid --role %q (supported: worker, broadcast, all)", opts.Role)
	}
	if opts.AllRuns && opts.Run != "" && opts.Run != runSelectorLatest {
		return fmt.Errorf("--run and --all-runs are mutually exclusive")
	}
	if opts.AllContainers && opts.Container != "" {
		return fmt.Errorf("--container and --all-containers are mutually exclusive")
	}
	if opts.MaxLogRequests <= 0 {
		opts.MaxLogRequests = DefaultMaxLogRequests
	}
	if opts.PodRunningTimeout <= 0 {
		opts.PodRunningTimeout = DefaultPodRunningTimeout
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultLogPollInterval
	}

	var (
		targets []logTarget
		err     error
	)
	if opts.Follow {
		targets, err = waitForLogTargets(ctx, clients.Client, ref, namespace, opts, pollInterval)
		if err != nil {
			return err
		}
	} else {
		item, inspectErr := Inspect(ctx, clients.Client, ref, namespace, CollectOptions{})
		if inspectErr != nil {
			return inspectErr
		}
		targets, err = resolveLogTargets(ctx, clients.Client, item, opts)
		if err != nil {
			return err
		}
	}

	// Separate startable targets from still-pending targets.
	var runnable []logTarget
	for _, t := range targets {
		if !t.ready {
			_, _ = fmt.Fprintf(errOut, "skipping pending pod %s/%s (phase=%s)\n", t.namespace, t.podName, t.phase)
			continue
		}
		runnable = append(runnable, t)
	}
	if len(runnable) == 0 {
		return nil
	}
	if len(runnable) > opts.MaxLogRequests {
		return fmt.Errorf("matched %d log streams, exceeding --max-log-requests=%d; narrow with --node or increase --max-log-requests", len(runnable), opts.MaxLogRequests)
	}

	podLogOpts := buildPodLogOptions(opts)
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		errCh    = make(chan error, len(runnable))
		multiCtr = hasMultipleContainers(runnable)
	)
	for _, tgt := range runnable {
		streamOpts := podLogOpts.DeepCopy()
		if tgt.container != "" {
			streamOpts.Container = tgt.container
		}
		prefix := formatLogPrefix(tgt, opts.Prefix, multiCtr || opts.AllContainers)
		wg.Add(1)
		go func(t logTarget, p string, lo *corev1.PodLogOptions) {
			defer wg.Done()
			rc, openErr := clients.Logs.OpenLogStream(ctx, t.namespace, t.podName, lo)
			if openErr != nil {
				if ctx.Err() == nil {
					errCh <- fmt.Errorf("open log stream for pod %s/%s (container=%s): %w", t.namespace, t.podName, lo.Container, openErr)
				}
				return
			}
			defer func() { _ = rc.Close() }()

			if copyErr := copyPrefixedLines(rc, out, &mu, p); copyErr != nil && ctx.Err() == nil && !errors.Is(copyErr, io.EOF) {
				errCh <- fmt.Errorf("stream logs for pod %s/%s: %w", t.namespace, t.podName, copyErr)
			}
		}(tgt, prefix, streamOpts)
	}

	wg.Wait()
	close(errCh)
	var errs []error
	for e := range errCh {
		errs = append(errs, e)
	}
	return errors.Join(errs...)
}

func waitForLogTargets(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts LogOptions, pollInterval time.Duration) ([]logTarget, error) {
	deadline := time.Now().Add(opts.PodRunningTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, err := Inspect(ctx, c, ref, namespace, CollectOptions{})
		if err != nil {
			return nil, err
		}
		if failErr := checkLogWaitAbort(item, opts); failErr != nil {
			return nil, failErr
		}
		targets, err := resolveLogTargets(ctx, c, item, opts)
		if err != nil {
			return nil, err
		}
		for _, t := range targets {
			if t.ready {
				return targets, nil
			}
		}

		if time.Now().After(deadline) {
			if len(targets) == 0 {
				return nil, fmt.Errorf("timed out after %s waiting for matching pods to appear for %s/%s", opts.PodRunningTimeout, ref.Kind, ref.Name)
			}
			return nil, fmt.Errorf("timed out after %s waiting for matching pods to start running for %s/%s", opts.PodRunningTimeout, ref.Kind, ref.Name)
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func checkLogWaitAbort(item *ResourceInspection, opts LogOptions) error {
	if opts.Role == controller.DaemonJobLabelRoleBroadcast {
		return nil
	}
	if item.Kind == KindDaemonJob && item.StatusSummary.State == "Degraded" {
		if len(item.Runs) > 0 && item.Runs[0].BroadcastJob != nil && item.Runs[0].BroadcastJob.Status == jobStatusFailed {
			return formatFailedRunError("broadcast Job failed before worker pods started", item.Runs[0].BroadcastJob, item.TerminationLogs)
		}
	}
	runSel := opts.Run
	if runSel == "" {
		runSel = runSelectorLatest
	}
	runs := selectRuns(item.Runs, runSel)
	if len(runs) > 0 && runs[0].BroadcastJob != nil && runs[0].BroadcastJob.Status == jobStatusFailed {
		return formatFailedRunError("broadcast Job failed before worker pods started", runs[0].BroadcastJob, item.TerminationLogs)
	}
	return nil
}

func formatFailedRunError(prefix string, bj *JobSummary, termLogs []TerminationEntry) error {
	msg := fmt.Sprintf("%s: Job/%s (%s: %s)", prefix, bj.Name, bj.Reason, bj.Message)
	if len(termLogs) > 0 {
		parts := make([]string, 0, len(termLogs))
		for _, tl := range termLogs {
			parts = append(parts, fmt.Sprintf("[%s/%s] %s exit=%d message=%q", displayNode(tl.NodeName), tl.PodName, tl.ContainerName, tl.ExitCode, tl.Message))
		}
		msg += "\n" + strings.Join(parts, "\n")
	}
	return errors.New(msg)
}

type podRef struct {
	namespace string
	name      string
	nodeName  string
	role      string
}

func resolveLogTargets(ctx context.Context, c client.Client, item *ResourceInspection, opts LogOptions) ([]logTarget, error) {
	nodeFilter := map[string]struct{}{}
	for _, n := range opts.Nodes {
		nodeFilter[n] = struct{}{}
	}
	matchNode := func(n string) bool {
		if len(nodeFilter) == 0 {
			return true
		}
		_, ok := nodeFilter[n]
		return ok
	}
	runSelector := opts.Run
	if opts.AllRuns {
		runSelector = runSelectorAll
	} else if runSelector == "" {
		runSelector = runSelectorLatest
	}

	var podRefs []podRef
	seen := map[string]struct{}{}
	addPod := func(ns, name, node, role string) {
		key := ns + "/" + name
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		podRefs = append(podRefs, podRef{namespace: ns, name: name, nodeName: node, role: role})
	}

	if item.Kind == KindDaemonCronJobSet {
		if opts.Role == controller.DaemonJobLabelRoleWorker || opts.Role == runSelectorAll {
			collectCronJobSetPodRefs(item, opts, runSelector, matchNode, addPod)
		}
	} else {
		collectBroadcastPodRefs(item, opts.Role, runSelector, matchNode, addPod)
	}

	targets := make([]logTarget, 0, len(podRefs))
	for _, pr := range podRefs {
		pod := &corev1.Pod{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: pr.namespace, Name: pr.name}, pod); err != nil {
			return nil, fmt.Errorf("get pod %s/%s: %w", pr.namespace, pr.name, err)
		}
		ready := isPodLogReadable(pod)
		containers := resolveContainers(pod, opts.Container, opts.AllContainers)
		if len(containers) == 0 {
			targets = append(targets, logTarget{
				namespace: pr.namespace,
				podName:   pr.name,
				nodeName:  pr.nodeName,
				role:      pr.role,
				phase:     pod.Status.Phase,
				ready:     ready,
			})
			continue
		}
		for _, cn := range containers {
			targets = append(targets, logTarget{
				namespace: pr.namespace,
				podName:   pr.name,
				nodeName:  pr.nodeName,
				role:      pr.role,
				container: cn,
				phase:     pod.Status.Phase,
				ready:     ready,
			})
		}
	}
	return targets, nil
}

func collectCronJobSetPodRefs(item *ResourceInspection, opts LogOptions, runSelector string, matchNode func(string) bool, addPod func(string, string, string, string)) {
	if opts.Run != "" && opts.Run != runSelectorLatest {
		for _, run := range selectRuns(item.Runs, opts.Run) {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
		return
	}
	for _, ncj := range item.NodeCronJobs {
		if !matchNode(ncj.NodeName) {
			continue
		}
		for _, jw := range selectNodeCronJobs(ncj.Jobs, runSelector) {
			for _, p := range jw.Pods {
				addPod(p.Namespace, p.Name, ncj.NodeName, controller.DaemonJobLabelRoleWorker)
			}
		}
	}
	if opts.AllRuns {
		for _, run := range item.Runs {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
	}
}

func collectBroadcastPodRefs(item *ResourceInspection, role, runSelector string, matchNode func(string) bool, addPod func(string, string, string, string)) {
	wantWorker := role == controller.DaemonJobLabelRoleWorker || role == runSelectorAll
	wantBroadcast := role == controller.DaemonJobLabelRoleBroadcast || role == runSelectorAll
	for _, run := range selectRuns(item.Runs, runSelector) {
		if wantBroadcast {
			for _, bp := range run.BroadcastPod {
				addPod(bp.Namespace, bp.Name, bp.NodeName, controller.DaemonJobLabelRoleBroadcast)
			}
		}
		if wantWorker {
			appendWorkerPodRefs(run.Workers, matchNode, addPod)
		}
	}
}

func appendWorkerPodRefs(workers []WorkerSummary, matchNode func(string) bool, addPod func(string, string, string, string)) {
	for _, w := range workers {
		if !matchNode(w.NodeName) {
			continue
		}
		for _, p := range w.Pods {
			addPod(p.Namespace, p.Name, w.NodeName, controller.DaemonJobLabelRoleWorker)
		}
	}
}

func isPodLogReadable(pod *corev1.Pod) bool {
	if pod.Status.Phase == corev1.PodRunning || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
		return true
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Running != nil || cs.State.Terminated != nil {
			return true
		}
	}
	for _, cs := range pod.Status.InitContainerStatuses {
		if cs.State.Running != nil || cs.State.Terminated != nil {
			return true
		}
	}
	return false
}

func resolveContainers(pod *corev1.Pod, explicit string, all bool) []string {
	if explicit != "" {
		return []string{explicit}
	}
	if all {
		var out []string
		for _, c := range pod.Spec.InitContainers {
			out = append(out, c.Name)
		}
		for _, c := range pod.Spec.Containers {
			out = append(out, c.Name)
		}
		return out
	}
	if len(pod.Spec.Containers) == 1 {
		return []string{pod.Spec.Containers[0].Name}
	}
	if len(pod.Spec.Containers) > 1 {
		out := make([]string, 0, len(pod.Spec.Containers))
		for _, c := range pod.Spec.Containers {
			out = append(out, c.Name)
		}
		return out
	}
	return nil
}

func hasMultipleContainers(targets []logTarget) bool {
	byPod := map[string]int{}
	for _, t := range targets {
		key := t.namespace + "/" + t.podName
		byPod[key]++
		if byPod[key] > 1 {
			return true
		}
	}
	return false
}

func buildPodLogOptions(opts LogOptions) *corev1.PodLogOptions {
	lo := &corev1.PodLogOptions{
		Follow:     opts.Follow,
		Previous:   opts.Previous,
		Timestamps: opts.Timestamps,
	}
	if opts.TailLines >= 0 {
		v := opts.TailLines
		lo.TailLines = &v
	}
	if opts.Since > 0 {
		t := metav1.NewTime(time.Now().Add(-opts.Since))
		lo.SinceTime = &t
	}
	return lo
}

func formatLogPrefix(t logTarget, enable, includeContainer bool) string {
	if !enable {
		return ""
	}
	head := displayNode(t.nodeName)
	if t.role == controller.DaemonJobLabelRoleBroadcast {
		head = controller.DaemonJobLabelRoleBroadcast
	}
	if includeContainer && t.container != "" {
		return fmt.Sprintf("[%s/%s/%s] ", head, t.podName, t.container)
	}
	return fmt.Sprintf("[%s/%s] ", head, t.podName)
}

func copyPrefixedLines(r io.Reader, w io.Writer, mu *sync.Mutex, prefix string) error {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			if !strings.HasSuffix(line, "\n") {
				line += "\n"
			}
			mu.Lock()
			_, writeErr := fmt.Fprintf(w, "%s%s", prefix, line)
			mu.Unlock()
			if writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}
