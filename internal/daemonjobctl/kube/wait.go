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
	"context"
	"fmt"
	"io"
	"time"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// WaitFor enumerates supported wait conditions.
type WaitFor string

const (
	WaitForComplete          WaitFor = "complete"
	WaitForAvailable         WaitFor = "available"
	WaitForBroadcastComplete WaitFor = "broadcast-complete"

	// DefaultWaitTimeout bounds `daemonjobctl wait` when --timeout is omitted.
	DefaultWaitTimeout      = 5 * time.Minute
	defaultWaitPollInterval = 1 * time.Second
)

// WaitOptions configures `daemonjobctl wait` behavior.
type WaitOptions struct {
	For          WaitFor
	Run          string // "" | "latest" | "next" | <id>
	Nodes        []string
	FailFast     bool
	Timeout      time.Duration
	PollInterval time.Duration
}

// ResolveWaitFor validates and computes the effective WaitFor condition for a ResourceKind.
func ResolveWaitFor(kind ResourceKind, opts WaitOptions) (WaitFor, error) {
	waitFor, err := defaultWaitFor(kind, opts)
	if err != nil {
		return "", err
	}
	if err := validateWaitForKind(kind, waitFor, opts.Run); err != nil {
		return "", err
	}
	return waitFor, nil
}

func defaultWaitFor(kind ResourceKind, opts WaitOptions) (WaitFor, error) {
	if opts.For != "" {
		switch opts.For {
		case WaitForComplete, WaitForAvailable, WaitForBroadcastComplete:
			return opts.For, nil
		default:
			return "", fmt.Errorf("invalid --for condition %q (supported: complete, available, broadcast-complete)", opts.For)
		}
	}
	switch kind {
	case KindDaemonJob:
		return WaitForComplete, nil
	case KindDaemonCronJob, KindDaemonCronJobSet:
		if opts.Run != "" {
			return WaitForComplete, nil
		}
		return WaitForAvailable, nil
	default:
		return "", fmt.Errorf("unsupported resource kind %q", kind)
	}
}

func validateWaitForKind(kind ResourceKind, waitFor WaitFor, runSel string) error {
	if kind == KindDaemonJob {
		if runSel != "" {
			return fmt.Errorf("--run is not supported for DaemonJob")
		}
		if waitFor == WaitForAvailable {
			return fmt.Errorf("--for=available is only supported for DaemonCronJob and DaemonCronJobSet")
		}
		return nil
	}
	if kind == KindDaemonCronJobSet && waitFor == WaitForBroadcastComplete {
		return fmt.Errorf("--for=broadcast-complete is not supported for DaemonCronJobSet (it has no broadcast Job)")
	}
	if (waitFor == WaitForComplete || waitFor == WaitForBroadcastComplete) && runSel == "" {
		return fmt.Errorf("--run (latest|next|<id>) is required when using --for=%s on %s", waitFor, kind)
	}
	return nil
}

// Wait blocks until the requested condition is satisfied, fails (under FailFast or terminal failure),
// or times out.
func Wait(ctx context.Context, c client.Client, ref ResourceRef, namespace string, opts WaitOptions, errOut io.Writer) error {
	waitFor, err := ResolveWaitFor(ref.Kind, opts)
	if err != nil {
		return err
	}
	waitCtx := ctx
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		waitCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultWaitPollInterval
	}

	switch ref.Kind {
	case KindDaemonJob:
		return waitDaemonJob(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval, errOut)
	case KindDaemonCronJob:
		return waitDaemonCronJob(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval)
	case KindDaemonCronJobSet:
		return waitDaemonCronJobSet(waitCtx, c, ref.Name, namespace, waitFor, opts, pollInterval)
	default:
		return fmt.Errorf("unsupported resource kind %q", ref.Kind)
	}
}

func waitDaemonJob(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration, errOut io.Writer) error {
	warnedSuspend := false
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonJob, Name: name}, namespace, CollectOptions{})
		if err != nil {
			return err
		}
		if !warnedSuspend && item.SpecSummary.Suspend != nil && *item.SpecSummary.Suspend {
			_, _ = fmt.Fprintf(errOut, "warning: DaemonJob %s/%s has spec.jobTemplate.spec.suspend=true; worker Jobs will not start until resumed\n", namespace, name)
			warnedSuspend = true
		}
		if done, waitErr := evaluateDaemonJob(item, waitFor, opts); done {
			return waitErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonJob %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitDaemonCronJob(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration) error {
	existingUIDs, err := snapshotBroadcastUIDs(ctx, c, name, namespace, opts.Run)
	if err != nil {
		return err
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		item, inspectErr := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJob, Name: name}, namespace, CollectOptions{})
		if inspectErr != nil {
			return inspectErr
		}
		if done, waitErr := evaluateDaemonCronJob(item, waitFor, opts, existingUIDs); done {
			return waitErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonCronJob %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func snapshotBroadcastUIDs(ctx context.Context, c client.Client, name, namespace, runSel string) (map[types.UID]struct{}, error) {
	uids := map[types.UID]struct{}{}
	if runSel != runSelectorNext {
		return uids, nil
	}
	item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJob, Name: name}, namespace, CollectOptions{})
	if err != nil {
		return nil, err
	}
	for _, r := range item.Runs {
		if r.BroadcastJob != nil {
			uids[r.BroadcastJob.UID] = struct{}{}
		}
	}
	return uids, nil
}

func waitDaemonCronJobSet(ctx context.Context, c client.Client, name, namespace string, waitFor WaitFor, opts WaitOptions, pollInterval time.Duration) error {
	existingJobUIDs, err := snapshotCronJobSetUIDs(ctx, c, name, namespace, opts.Run)
	if err != nil {
		return err
	}
	targetNodes := makeStringSet(opts.Nodes)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		if waitFor == WaitForAvailable {
			item, inspectErr := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
			if inspectErr != nil {
				return inspectErr
			}
			if done, waitErr := evaluateConditionWait(item, daemonjobv1.TypeDaemonCronJobSetAvailable, daemonjobv1.TypeDaemonCronJobSetDegraded, opts.FailFast); done {
				return waitErr
			}
		} else {
			done, waitErr := checkDaemonCronJobSetRun(ctx, c, name, namespace, opts, existingJobUIDs, targetNodes)
			if done || waitErr != nil {
				return waitErr
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DaemonCronJobSet %s/%s (%s): %w", namespace, name, waitFor, ctx.Err())
		case <-ticker.C:
		}
	}
}

func snapshotCronJobSetUIDs(ctx context.Context, c client.Client, name, namespace, runSel string) (map[types.UID]struct{}, error) {
	uids := map[types.UID]struct{}{}
	if runSel != runSelectorNext {
		return uids, nil
	}
	item, err := Inspect(ctx, c, ResourceRef{Kind: KindDaemonCronJobSet, Name: name}, namespace, CollectOptions{})
	if err != nil {
		return nil, err
	}
	for _, ncj := range item.NodeCronJobs {
		for _, j := range ncj.Jobs {
			uids[j.Job.UID] = struct{}{}
		}
	}
	return uids, nil
}
