// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"context"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// newFinalizer returns the finalizer of Schedules. Unlike the default one, it
// keeps the status that Observe set.
func newFinalizer(kube client.Client) resource.Finalizer {
	return finalizer{resource.NewAPIFinalizer(kube, managed.FinalizerName)}
}

// finalizer adds the finalizer to a copy of the Schedule. The API server's
// answer to an update holds the stored status, which would replace the one that
// Observe just set and that is not stored yet. A schedule that was just adopted
// would lose its ID until the next poll, and with it the check for a changed
// name.
type finalizer struct{ resource.Finalizer }

func (f finalizer) AddFinalizer(ctx context.Context, obj resource.Object) error {
	updated, ok := obj.DeepCopyObject().(resource.Object)
	if !ok {
		return errors.New(errCopy)
	}
	if err := f.Finalizer.AddFinalizer(ctx, updated); err != nil {
		return err
	}
	obj.SetFinalizers(updated.GetFinalizers())
	obj.SetResourceVersion(updated.GetResourceVersion())
	return nil
}
