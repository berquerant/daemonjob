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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"strings"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/util"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
)

const (
	DaemonJobLabelRole = "daemonjob.berquerant.github.io/role"
	// The worker job is bound to a specific node.
	DaemonJobLabelRoleWorker = "worker"
	// The broadcast job creates the worker jobs.
	DaemonJobLabelRoleBroadcast = "broadcast"
	DaemonJobLabelDaemonJobName = "daemonjob.berquerant.github.io/daemonjob-name"
	DaemonJobLabelNode          = "daemonjob.berquerant.github.io/node"
	// Retain the namespace that the cluster-scoped resource depends on.
	DaemonJobLabelNamespace         = "daemonjob.berquerant.github.io/namespace"
	DaemonJobEnvSelfName            = "SELF_NAME"
	DaemonJobEnvNamespace           = "NAMESPACE"
	DaemonJobEnvDaemonJobName       = "DAEMON_JOB_NAME"
	DaemonJobEnvControllerUid       = "CONTROLLER_UID"
	DaemonJobBroadcastContainerName = "broadcast"
	DaemonJobResourceSuffix         = "dj"
	MaxCronJobNameLength            = 52
	MaxJobNameLength                = 63
	MaxLabelValueLength             = 63
)

func NewDaemonJobBroadcastArgs(daemonJob *daemonjobv1.DaemonJob, clusterRoleName, nodeClusterRoleName, image string) *DaemonJobBroadcastArgs {
	return &DaemonJobBroadcastArgs{
		DaemonJob:           daemonJob,
		ClusterRoleName:     clusterRoleName,
		NodeClusterRoleName: nodeClusterRoleName,
		Image:               image,
	}
}

// DaemonJobBroadcastArgs generates the resources required by DaemonJob.
type DaemonJobBroadcastArgs struct {
	DaemonJob           *daemonjobv1.DaemonJob
	ClusterRoleName     string
	NodeClusterRoleName string
	Image               string
}

func broadcastClusterRoleBindingName(namespace, name, suffix string) string {
	sum := sha256.Sum256([]byte(namespace + "\x00" + name + "\x00" + suffix))
	hash := hex.EncodeToString(sum[:6])
	prefix := strings.Trim(namespace+"-"+name, "-.")
	const maxPrefixLen = 46
	if len(prefix) > maxPrefixLen {
		prefix = strings.Trim(prefix[:maxPrefixLen], "-.")
	}
	if prefix == "" {
		return suffix + "-" + hash
	}
	return prefix + "-" + suffix + "-" + hash
}

// BoundedResourceName joins parts with "-" when the result fits within maxLen.
// If it exceeds maxLen, it truncates the prefix and appends a 12-char deterministic
// SHA-256 hex hash of the null-delimited parts so the result is always <= maxLen.
func BoundedResourceName(maxLen int, parts ...string) string {
	joined := strings.Trim(strings.Join(parts, "-"), "-.")
	if len(joined) <= maxLen {
		return joined
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	hash := hex.EncodeToString(sum[:6])
	if maxLen <= len(hash) {
		return hash[:maxLen]
	}
	prefixLen := maxLen - len(hash) - 1
	prefix := strings.Trim(joined[:prefixLen], "-.")
	if prefix == "" {
		return hash
	}
	return prefix + "-" + hash
}

// BoundedLabelValue ensures v fits within Kubernetes's 63-char label value limit.
func BoundedLabelValue(v string) string {
	return BoundedResourceName(MaxLabelValueLength, v)
}

func (a DaemonJobBroadcastArgs) ResourceName() string {
	return BoundedResourceName(MaxJobNameLength, a.DaemonJob.Name, DaemonJobResourceSuffix)
}

func (a DaemonJobBroadcastArgs) JobName() string {
	return a.ResourceName()
}

func (a DaemonJobBroadcastArgs) serviceAccountName() string {
	return a.ResourceName()
}

func (a DaemonJobBroadcastArgs) namespace() string {
	return a.DaemonJob.Namespace
}

func (a DaemonJobBroadcastArgs) commonLabels() map[string]string {
	x := util.CommonLabels()
	x[DaemonJobLabelDaemonJobName] = a.DaemonJob.Name
	x[DaemonJobLabelRole] = DaemonJobLabelRoleBroadcast
	x["app.kubernetes.io/instance"] = BoundedLabelValue(a.DaemonJob.Name)
	x["app.kubernetes.io/component"] = x[DaemonJobLabelRole]
	return x
}

// ClusterRoleBinding allows a broadcast job to read cluster-scoped Nodes.
func (a DaemonJobBroadcastArgs) ClusterRoleBinding() *rbacv1.ClusterRoleBinding {
	crb := new(rbacv1.ClusterRoleBinding)
	crb.Name = broadcastClusterRoleBindingName(a.namespace(), a.DaemonJob.Name, DaemonJobResourceSuffix)
	crb.Labels = a.commonLabels()
	crb.Labels[DaemonJobLabelNamespace] = a.namespace() // Keep namespace.
	crb.Subjects = []rbacv1.Subject{
		{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      a.serviceAccountName(),
			Namespace: a.namespace(),
		},
	}
	crb.RoleRef = rbacv1.RoleRef{
		Kind:     "ClusterRole",
		Name:     a.NodeClusterRoleName,
		APIGroup: rbacv1.GroupName,
	}
	return crb
}

// RoleBinding allows a broadcast job to get the originating CR and create worker Jobs within its own namespace.
func (a DaemonJobBroadcastArgs) RoleBinding() *rbacv1.RoleBinding {
	rb := new(rbacv1.RoleBinding)
	rb.Name = a.serviceAccountName()
	rb.Namespace = a.namespace()
	rb.Labels = a.commonLabels()
	rb.Subjects = []rbacv1.Subject{
		{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      a.serviceAccountName(),
			Namespace: a.namespace(),
		},
	}
	rb.RoleRef = rbacv1.RoleRef{
		Kind:     "ClusterRole",
		Name:     a.ClusterRoleName,
		APIGroup: rbacv1.GroupName,
	}
	return rb
}

func (a DaemonJobBroadcastArgs) ServiceAccount() *corev1.ServiceAccount {
	sa := new(corev1.ServiceAccount)
	sa.Name = a.serviceAccountName()
	sa.Namespace = a.namespace()
	sa.Labels = a.commonLabels()
	return sa
}

func (a DaemonJobBroadcastArgs) Job() *batchv1.Job {
	job := new(batchv1.Job)
	dJob := a.DaemonJob.DeepCopy()
	dJobTmpl := dJob.Spec.JobTemplate
	bJobSpec := dJob.Spec.BroadcastJobSpec

	meta := &job.ObjectMeta
	meta.Name = a.JobName()
	meta.Namespace = a.namespace()
	meta.Annotations = maps.Clone(dJobTmpl.Metadata.Annotations)
	meta.Labels = maps.Clone(dJobTmpl.Metadata.Labels)
	if meta.Labels == nil {
		meta.Labels = map[string]string{}
	}
	maps.Copy(meta.Labels, a.commonLabels())

	job.Spec.BackoffLimit = new(int32(0))
	job.Spec.Template = a.broadcastPodTemplate(meta.Annotations, meta.Labels, bJobSpec)
	return job
}

func (a DaemonJobBroadcastArgs) broadcastPodTemplate(annotations, labels map[string]string, bJobSpec daemonjobv1.DaemonJobBroadcastJobSpec) corev1.PodTemplateSpec {
	var tmpl corev1.PodTemplateSpec
	tmpl.Annotations = maps.Clone(annotations)
	tmpl.Labels = maps.Clone(labels)
	tmpl.Spec.RestartPolicy = corev1.RestartPolicyNever
	tmpl.Spec.ServiceAccountName = a.serviceAccountName()
	tmpl.Spec.SecurityContext = &corev1.PodSecurityContext{
		RunAsNonRoot:   new(true),
		SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}
	tmpl.Spec.Affinity = bJobSpec.Affinity
	tmpl.Spec.ImagePullSecrets = bJobSpec.ImagePullSecrets
	tmpl.Spec.NodeName = bJobSpec.NodeName
	tmpl.Spec.NodeSelector = bJobSpec.NodeSelector
	tmpl.Spec.PreemptionPolicy = bJobSpec.PreemptionPolicy
	tmpl.Spec.Priority = bJobSpec.Priority
	tmpl.Spec.PriorityClassName = bJobSpec.PriorityClassName
	tmpl.Spec.SchedulerName = bJobSpec.SchedulerName
	tmpl.Spec.Tolerations = bJobSpec.Tolerations
	tmpl.Spec.TopologySpreadConstraints = bJobSpec.TopologySpreadConstraints
	tmpl.Spec.Volumes = []corev1.Volume{{Name: "tmp", EmptyDir: new(corev1.EmptyDirVolumeSource)}}
	tmpl.Spec.Containers = []corev1.Container{
		{
			Name:         DaemonJobBroadcastContainerName,
			Image:        a.Image,
			Resources:    bJobSpec.Resources,
			VolumeMounts: []corev1.VolumeMount{{Name: "tmp", MountPath: "/tmp"}},
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: new(false),
				ReadOnlyRootFilesystem:   new(true),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			Env: broadcastEnvVars(),
		},
	}
	return tmpl
}

func broadcastEnvVars() []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: DaemonJobEnvSelfName, ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.labels['batch.kubernetes.io/job-name']"}}},
		{Name: DaemonJobEnvNamespace, ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.namespace"}}},
		{Name: DaemonJobEnvControllerUid, ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.labels['batch.kubernetes.io/controller-uid']"}}},
		{Name: DaemonJobEnvDaemonJobName, ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: fmt.Sprintf(`metadata.labels['%s']`, DaemonJobLabelDaemonJobName)}}},
	}
}
