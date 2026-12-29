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
	"strings"

	"github.com/berquerant/daemonjob/internal/daemonjobctl"
)

// ResourceKind identifies one of the three daemonjob Custom Resource kinds.
type ResourceKind string

const (
	KindDaemonJob        ResourceKind = daemonjobctl.KindDaemonJob
	KindDaemonCronJob    ResourceKind = daemonjobctl.KindDaemonCronJob
	KindDaemonCronJobSet ResourceKind = daemonjobctl.KindDaemonCronJobSet
)

// ResourceRef represents a parsed resource reference from CLI positional arguments.
type ResourceRef struct {
	Kind ResourceKind
	Name string
}

// String returns "<kind>/<name>" (or "<kind>" if Name is empty).
func (r ResourceRef) String() string {
	if r.Name == "" {
		return string(r.Kind)
	}
	return fmt.Sprintf("%s/%s", r.Kind, r.Name)
}

// AllKinds returns all supported daemonjob Custom Resource kinds in canonical order.
func AllKinds() []ResourceKind {
	return []ResourceKind{
		KindDaemonJob,
		KindDaemonCronJob,
		KindDaemonCronJobSet,
	}
}

// ParseKind normalizes a kind string (case-insensitive) including plural and short aliases.
func ParseKind(raw string) (ResourceKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "daemonjob", "daemonjobs", "dj":
		return KindDaemonJob, nil
	case "daemoncronjob", "daemoncronjobs", "dcj":
		return KindDaemonCronJob, nil
	case "daemoncronjobset", "daemoncronjobsets", "dcjs":
		return KindDaemonCronJobSet, nil
	default:
		return "", fmt.Errorf("unknown resource kind %q (supported: daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs)", raw)
	}
}

// ParseResourceArgs parses either ["<kind>/<name>"] or ["<kind>", "<name>"] (or ["<kind>"] when requireName is false).
func ParseResourceArgs(args []string, requireName bool) (ResourceRef, error) {
	if len(args) == 0 {
		return ResourceRef{}, fmt.Errorf("resource kind is required (daemonjob|dj, daemoncronjob|dcj, daemoncronjobset|dcjs)")
	}
	if len(args) > 2 {
		return ResourceRef{}, fmt.Errorf("expected at most 2 positional arguments (<kind> [name] or <kind>/<name>), got %d", len(args))
	}

	if strings.Contains(args[0], "/") {
		if len(args) != 1 {
			return ResourceRef{}, fmt.Errorf("unexpected extra argument %q when using <kind>/<name> syntax", args[1])
		}
		parts := strings.SplitN(args[0], "/", 2)
		kind, err := ParseKind(parts[0])
		if err != nil {
			return ResourceRef{}, err
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			return ResourceRef{}, fmt.Errorf("resource name cannot be empty in %q", args[0])
		}
		return ResourceRef{Kind: kind, Name: name}, nil
	}

	kind, err := ParseKind(args[0])
	if err != nil {
		return ResourceRef{}, err
	}
	var name string
	if len(args) == 2 {
		name = strings.TrimSpace(args[1])
		if name == "" {
			return ResourceRef{}, fmt.Errorf("resource name cannot be empty")
		}
	}
	if requireName && name == "" {
		return ResourceRef{}, fmt.Errorf("resource name is required for %s (usage: <kind> <name> or <kind>/<name>)", kind)
	}
	return ResourceRef{Kind: kind, Name: name}, nil
}
