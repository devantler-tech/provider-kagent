// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ScheduleParameters are the configurable fields of a Schedule.
type ScheduleParameters struct {
	// AgentName is the kagent Agent to run, in the Schedule's own
	// namespace. Immutable: kagent never moves a schedule to another Agent.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.forProvider.agentName is immutable"
	AgentName string `json:"agentName"`

	// Cron is when the Agent runs, as five cron fields.
	// +kubebuilder:validation:MinLength=9
	// +kubebuilder:validation:MaxLength=256
	Cron string `json:"cron"`

	// TimeZone is the IANA time zone of cron, such as Europe/Copenhagen.
	// If you leave it out, a new schedule uses UTC and an existing one keeps
	// its own.
	// +optional
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	TimeZone *string `json:"timeZone,omitempty"`

	// Prompt is what each run asks the Agent. Never put a secret here.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32768
	// +kubebuilder:validation:Pattern=`\S`
	Prompt string `json:"prompt"`

	// Paused stops new runs without deleting the schedule. If you leave it
	// out, a new schedule runs and an existing one stays as it is.
	// +optional
	Paused *bool `json:"paused,omitempty"`

	// ExecutionTimeout is how long a run may take before kagent cancels it.
	// If you leave it out, a new schedule uses 15m and an existing one keeps
	// its own.
	// +optional
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('0s')",message="spec.forProvider.executionTimeout must be positive"
	ExecutionTimeout *metav1.Duration `json:"executionTimeout,omitempty"`
}

// ScheduleObservation are the observable fields of a Schedule.
type ScheduleObservation struct {
	// ID is the ID kagent gave the schedule.
	ID string `json:"id,omitempty"`

	// NextExecutionTime is when kagent starts the next run. A paused
	// schedule has none.
	NextExecutionTime *metav1.Time `json:"nextExecutionTime,omitempty"`

	// Differs names the fields that differ from the spec.
	Differs []string `json:"differs,omitempty"`
}

// A ScheduleSpec defines the desired state of a Schedule.
type ScheduleSpec struct {
	xpv2.ManagedResourceSpec `json:",inline"`

	ForProvider ScheduleParameters `json:"forProvider"`
}

// A ScheduleStatus represents the observed state of a Schedule.
type ScheduleStatus struct {
	xpv2.ManagedResourceStatus `json:",inline"`

	AtProvider ScheduleObservation `json:"atProvider,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:storageversion
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="READY",type="string",JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="SYNCED",type="string",JSONPath=".status.conditions[?(@.type=='Synced')].status"
// +kubebuilder:printcolumn:name="CRON",type="string",JSONPath=".spec.forProvider.cron"
// +kubebuilder:printcolumn:name="PAUSED",type="boolean",JSONPath=".spec.forProvider.paused"
// +kubebuilder:printcolumn:name="NEXT",type="date",JSONPath=".status.atProvider.nextExecutionTime",priority=1
// +kubebuilder:printcolumn:name="AGE",type="date",JSONPath=".metadata.creationTimestamp"
// +kubebuilder:resource:scope=Namespaced,categories={crossplane,managed,kagent}

// A Schedule runs a kagent Agent of its own namespace on a cron schedule.
// kagent knows it by the name in the crossplane.io/external-name annotation,
// which defaults to the resource's name. A schedule that already has that name
// and Agent is adopted with its ID and its runs, and changing the annotation
// later renames it. The provider calls kagent
// without credentials, so spec.providerConfigRef is not used.
type Schedule struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ScheduleSpec   `json:"spec"`
	Status ScheduleStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ScheduleList contains a list of Schedule.
type ScheduleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Schedule `json:"items"`
}
