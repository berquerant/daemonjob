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
	ready     bool
}

// StreamLogs resolves matching Pods for ref, waits up to PodRunningTimeout under Follow when
// Pods have not yet appeared or started (e.g. during broadcast execution), and streams logs
// with optional prefixes until all streams reach EOF or ctx is canceled.
func StreamLogs(ctx context.Context, clients *Clients, ref ResourceRef, namespace string, opts LogOptions, out, errOut io.Writer) error {
	normalized, err := normalizeLogOptions(opts)
	if err != nil {
		return err
	}
	targets, err := fetchLogTargets(ctx, clients.Client, ref, namespace, normalized)
	if err != nil {
		return err
	}
	runnable := filterRunnableTargets(targets, errOut)
	if len(runnable) == 0 {
		return nil
	}
	if len(runnable) > normalized.MaxLogRequests {
		return fmt.Errorf("matched %d log streams, exceeding --max-log-requests=%d; narrow with --node or increase --max-log-requests", len(runnable), normalized.MaxLogRequests)
	}
	return streamRunnableTargets(ctx, clients.Logs, runnable, normalized, out)
}

func normalizeLogOptions(opts LogOptions) (LogOptions, error) {
	if opts.Role == "" {
		opts.Role = controller.DaemonJobLabelRoleWorker
	}
	switch opts.Role {
	case controller.DaemonJobLabelRoleWorker, controller.DaemonJobLabelRoleBroadcast, runSelectorAll:
	default:
		return opts, fmt.Errorf("invalid --role %q (supported: worker, broadcast, all)", opts.Role)
	}
	if opts.AllRuns && opts.Run != "" && opts.Run != runSelectorLatest {
		return opts, fmt.Errorf("--run and --all-runs are mutually exclusive")
	}
	if opts.AllContainers && opts.Container != "" {
		return opts, fmt.Errorf("--container and --all-containers are mutually exclusive")
	}
	if opts.MaxLogRequests <= 0 {
		opts.MaxLogRequests = DefaultMaxLogRequests
	}
	if opts.PodRunningTimeout <= 0 {
		opts.PodRunningTimeout = DefaultPodRunningTimeout
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = defaultLogPollInterval
	}
	return opts, nil
}

func fetchLogTargets(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts LogOptions) ([]logTarget, error) {
	if opts.Follow {
		return waitForLogTargets(ctx, c, ref, namespace, opts, opts.PollInterval)
	}
	item, err := Inspect(ctx, c, ref, namespace, CollectOptions{})
	if err != nil {
		return nil, err
	}
	return resolveLogTargets(ctx, c, item, opts)
}

func filterRunnableTargets(targets []logTarget, errOut io.Writer) []logTarget {
	var runnable []logTarget
	for _, t := range targets {
		if !t.ready {
			_, _ = fmt.Fprintf(errOut, "skipping pending pod %s/%s (phase=%s)\n", t.namespace, t.podName, t.phase)
			continue
		}
		runnable = append(runnable, t)
	}
	return runnable
}

func streamRunnableTargets(ctx context.Context, opener PodLogOpener, runnable []logTarget, opts LogOptions, out io.Writer) error {
	podLogOpts := buildPodLogOptions(opts)
	multiCtr := hasMultipleContainers(runnable) || opts.AllContainers
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		errCh = make(chan error, len(runnable))
	)
	for _, tgt := range runnable {
		streamOpts := podLogOpts.DeepCopy()
		if tgt.container != "" {
			streamOpts.Container = tgt.container
		}
		prefix := formatLogPrefix(tgt, opts.Prefix, multiCtr)
		wg.Add(1)
		go streamSingleTarget(ctx, opener, tgt, prefix, streamOpts, out, &mu, &wg, errCh)
	}
	wg.Wait()
	close(errCh)
	var errs []error
	for e := range errCh {
		errs = append(errs, e)
	}
	return errors.Join(errs...)
}

func streamSingleTarget(
	ctx context.Context,
	opener PodLogOpener,
	t logTarget,
	prefix string,
	lo *corev1.PodLogOptions,
	out io.Writer,
	mu *sync.Mutex,
	wg *sync.WaitGroup,
	errCh chan<- error,
) {
	defer wg.Done()
	rc, openErr := opener.OpenLogStream(ctx, t.namespace, t.podName, lo)
	if openErr != nil {
		if ctx.Err() == nil {
			errCh <- fmt.Errorf("open log stream for pod %s/%s (container=%s): %w", t.namespace, t.podName, lo.Container, openErr)
		}
		return
	}
	defer func() { _ = rc.Close() }()

	if copyErr := copyPrefixedLines(rc, out, mu, prefix); copyErr != nil && ctx.Err() == nil && !errors.Is(copyErr, io.EOF) {
		errCh <- fmt.Errorf("stream logs for pod %s/%s: %w", t.namespace, t.podName, copyErr)
	}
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
