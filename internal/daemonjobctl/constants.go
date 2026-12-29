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

package daemonjobctl

const (
	KindDaemonJob        = "DaemonJob"
	KindDaemonCronJob    = "DaemonCronJob"
	KindDaemonCronJobSet = "DaemonCronJobSet"

	DefaultNamespace = "default"
	DefaultLabelName = "app.kubernetes.io/name"
	DefaultContainer = "main"
	DefaultImage     = "debian:trixie-slim"
	DefaultShell     = "bash"
	DefaultCommand   = "echo Hello from node"

	// LabelManualRun groups Jobs created by a single `daemonjobctl trigger` invocation.
	LabelManualRun = "daemonjob.berquerant.github.io/manual-run"
	// AnnotationCronJobInstantiate is the standard Kubernetes annotation marking manually created Jobs.
	AnnotationCronJobInstantiate = "cronjob.kubernetes.io/instantiate"
	// InstantiateManual is the value assigned to AnnotationCronJobInstantiate for manual triggers.
	InstantiateManual = "manual"
)
