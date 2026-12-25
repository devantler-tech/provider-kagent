// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package schedule_test

import (
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	xpfake "github.com/crossplane/crossplane-runtime/v2/pkg/resource/fake"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/devantler-tech/provider-kagent/apis/v1alpha1"
	"github.com/devantler-tech/provider-kagent/internal/clients/kagent/apiv1"
	"github.com/devantler-tech/provider-kagent/internal/controller/schedule"
)

// manager is a fake manager that also records events.
type manager struct{ *xpfake.Manager }

func (manager) GetEventRecorderFor(string) record.EventRecorder { return record.NewFakeRecorder(10) }

// TestAnAdoptedScheduleKeepsItsID adopts a schedule with the reconciler that
// Setup uses and changes the name right after. The ID must be stored by then:
// without it, the provider would create a second schedule.
func TestAnAdoptedScheduleKeepsItsID(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := v1alpha1.SchemeBuilder.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	cr := resource()
	// The API server sets this default. Without it the reconciler is paused.
	cr.Spec.ManagementPolicies = xpv2.ManagementPolicies{xpv2.ManagementActionAll}
	kube := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cr).WithStatusSubresource(cr).Build()
	s := &server{runs: []*apiv1.ScheduledRun{run("live-id", "team", "helper", "nightly")}}
	flags := &feature.Flags{}
	flags.Enable(feature.EnableBetaManagementPolicies)
	r := schedule.NewReconciler(manager{&xpfake.Manager{Client: kube, Scheme: scheme}},
		controller.Options{Logger: logging.NewNopLogger(), Features: flags}, s)
	key := client.ObjectKeyFromObject(cr)
	reconcileOnce := func() {
		t.Helper()
		if _, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		if err := kube.Get(t.Context(), key, cr); err != nil {
			t.Fatal(err)
		}
	}

	reconcileOnce()
	if len(cr.GetFinalizers()) != 1 || cr.GetCondition(xpv2.TypeSynced).Status != corev1.ConditionTrue {
		t.Fatalf("the schedule was not adopted: finalizers %v, conditions %v", cr.GetFinalizers(), cr.Status.Conditions)
	}
	if cr.Status.AtProvider.ID != "live-id" || cr.GetCondition(xpv2.TypeReady).Status != corev1.ConditionTrue {
		t.Errorf("status after adopting: ID %q, conditions %v", cr.Status.AtProvider.ID, cr.Status.Conditions)
	}

	meta.SetExternalName(cr, "renamed")
	if err := kube.Update(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	reconcileOnce()
	if len(s.runs) != 1 || len(s.writes) != 0 {
		t.Errorf("kagent has %d schedules after writes %v, want the adopted one alone", len(s.runs), s.writes)
	}
}
