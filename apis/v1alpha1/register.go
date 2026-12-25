// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"reflect"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Package type metadata.
const (
	Group   = "kagent.m.crossplane.io"
	Version = "v1alpha1"
)

var (
	// SchemeGroupVersion is group version used to register these objects
	SchemeGroupVersion = schema.GroupVersion{Group: Group, Version: Version}

	// SchemeBuilder is used to add go types to the GroupVersionKind scheme
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)
)

// Schedule type metadata.
var (
	ScheduleKind             = reflect.TypeOf(Schedule{}).Name()
	ScheduleGroupKind        = schema.GroupKind{Group: Group, Kind: ScheduleKind}.String()
	ScheduleGroupVersionKind = SchemeGroupVersion.WithKind(ScheduleKind)
)

// addKnownTypes registers every kind and its list.
func addKnownTypes(s *runtime.Scheme) error {
	s.AddKnownTypes(SchemeGroupVersion, &Schedule{}, &ScheduleList{})
	metav1.AddToGroupVersion(s, SchemeGroupVersion)
	return nil
}
