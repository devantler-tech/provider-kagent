// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

// Package schedule reconciles Schedule managed resources with the scheduled
// runs of a kagent server.
package schedule

import (
	"context"
	"strings"
	"time"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/statemetrics"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/devantler-tech/provider-kagent/apis/v1alpha1"
	"github.com/devantler-tech/provider-kagent/internal/clients/kagent/apiv1"
)

const (
	errList      = "cannot list the schedules of kagent"
	errPages     = "kagent did not finish its list of schedules"
	errDuplicate = "kagent has several schedules named %q for Agent %s/%s: delete all but one in its UI"
	errCreate    = "cannot create the schedule"
	errRenamed   = "kagent knows this schedule as %q, but its external name is now %q: make them the same again"
	errGone      = "the schedule no longer exists"
	errUpdate    = "cannot update the schedule"
	errDelete    = "cannot delete the schedule"
	errCopy      = "cannot copy the resource"

	// What a new schedule gets for the fields its resource leaves out.
	defaultTimeZone = "UTC"
	defaultTimeout  = 15 * time.Minute

	pageSize = 100
	// maxPages bounds a list whose pages never end.
	maxPages = 100
)

// Setup adds a controller that reconciles Schedules through c.
func Setup(mgr ctrl.Manager, o controller.Options, c apiv1.ScheduledRunServiceClient) error {
	if o.MetricOptions != nil && o.MetricOptions.MRStateMetrics != nil {
		if err := mgr.Add(statemetrics.NewMRStateRecorder(mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics,
			&v1alpha1.ScheduleList{}, o.MetricOptions.PollStateMetricInterval)); err != nil {
			return errors.Wrap(err, "cannot register the state metrics recorder")
		}
	}
	name := managed.ControllerName(v1alpha1.ScheduleGroupKind)
	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.Schedule{}).
		Complete(ratelimiter.NewReconciler(name, NewReconciler(mgr, o, c), o.GlobalRateLimiter))
}

// NewReconciler returns the reconciler of Schedules that Setup uses.
func NewReconciler(mgr ctrl.Manager, o controller.Options, c apiv1.ScheduledRunServiceClient) *managed.Reconciler {
	name := managed.ControllerName(v1alpha1.ScheduleGroupKind)
	opts := []managed.ReconcilerOption{
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithPollInterval(o.PollInterval),
		// Observe finds a schedule by its name, so a create whose answer was
		// lost is safe to retry.
		managed.WithDeterministicExternalName(true),
		managed.WithFinalizer(newFinalizer(mgr.GetClient())),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))), //nolint:staticcheck // Crossplane still uses the old events API, see https://github.com/crossplane/crossplane/issues/7152
		managed.WithTypedExternalConnector[*v1alpha1.Schedule](connector{client: c}),
	}
	if o.Features.Enabled(feature.EnableBetaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}
	if o.MetricOptions != nil {
		opts = append(opts, managed.WithMetricRecorder(o.MetricOptions.MRMetrics))
	}
	return managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.ScheduleGroupVersionKind), opts...)
}

type connector struct {
	client apiv1.ScheduledRunServiceClient
}

func (c connector) Connect(context.Context, *v1alpha1.Schedule) (managed.TypedExternalClient[*v1alpha1.Schedule], error) {
	return NewExternal(c.client), nil
}

// NewExternal returns the external client of one reconcile.
func NewExternal(c apiv1.ScheduledRunServiceClient) managed.TypedExternalClient[*v1alpha1.Schedule] {
	return &external{client: c}
}

type external struct {
	client apiv1.ScheduledRunServiceClient
	// live is what Observe found. Its etag makes Update refuse to overwrite
	// a change made since then.
	live *apiv1.ScheduledRun
}

// Observe finds the schedule and compares it.
func (e *external) Observe(ctx context.Context, cr *v1alpha1.Schedule) (managed.ExternalObservation, error) {
	live, err := e.find(ctx, cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	e.live = live
	cr.Status.AtProvider = v1alpha1.ScheduleObservation{}
	if live == nil {
		cr.SetConditions(xpv2.Unavailable())
		return managed.ExternalObservation{}, nil
	}
	differs := differing(config(cr, live.GetConfig()), live.GetConfig())
	cr.Status.AtProvider.ID = live.GetId()
	cr.Status.AtProvider.Differs = differs
	if next := live.GetNextExecutionTime(); next != nil {
		cr.Status.AtProvider.NextExecutionTime = &metav1.Time{Time: next.AsTime()}
	}
	cr.SetConditions(xpv2.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: len(differs) == 0,
		Diff:             strings.Join(differs, ", "),
	}, nil
}

// Create creates the schedule. Each attempt has a request ID of its own:
// kagent answers a repeated one with what it made then, even if that schedule
// has been deleted since.
func (e *external) Create(ctx context.Context, cr *v1alpha1.Schedule) (managed.ExternalCreation, error) {
	_, err := e.client.CreateScheduledRun(ctx, &apiv1.CreateScheduledRunRequest{
		Agent:     &apiv1.ResourceReference{Namespace: cr.GetNamespace(), Name: cr.Spec.ForProvider.AgentName},
		RequestId: string(uuid.NewUUID()),
		Config:    config(cr, nil),
	})
	return managed.ExternalCreation{}, errors.Wrap(err, errCreate)
}

// Update sends the whole configuration, because kagent replaces it.
func (e *external) Update(ctx context.Context, cr *v1alpha1.Schedule) (managed.ExternalUpdate, error) {
	if e.live == nil {
		return managed.ExternalUpdate{}, errors.New(errGone)
	}
	_, err := e.client.UpdateScheduledRun(ctx, &apiv1.UpdateScheduledRunRequest{
		ScheduledRunId: e.live.GetId(), Etag: e.live.GetEtag(), Config: config(cr, e.live.GetConfig()),
	})
	return managed.ExternalUpdate{}, errors.Wrap(err, errUpdate)
}

// Delete deletes the schedule. A run that has started goes on.
func (e *external) Delete(ctx context.Context, cr *v1alpha1.Schedule) (managed.ExternalDelete, error) {
	cr.SetConditions(xpv2.Deleting())
	if e.live == nil {
		return managed.ExternalDelete{}, nil
	}
	_, err := e.client.DeleteScheduledRun(ctx, &apiv1.DeleteScheduledRunRequest{ScheduledRunId: e.live.GetId()})
	if status.Code(err) == codes.NotFound {
		return managed.ExternalDelete{}, nil
	}
	return managed.ExternalDelete{}, errors.Wrap(err, errDelete)
}

func (e *external) Disconnect(context.Context) error { return nil }

// find returns the one schedule with the external name of cr for its Agent,
// or nil. kagent allows several with one name, and the provider does not guess.
// If the schedule cr had before has another name now, that is an error: cr
// would otherwise get a second schedule and leave the first one running.
func (e *external) find(ctx context.Context, cr *v1alpha1.Schedule) (*apiv1.ScheduledRun, error) {
	var found *apiv1.ScheduledRun
	name, namespace, agent := meta.GetExternalName(cr), cr.GetNamespace(), cr.Spec.ForProvider.AgentName
	token := ""
	for range maxPages {
		page, err := e.client.ListScheduledRuns(ctx, &apiv1.ListScheduledRunsRequest{
			Page: &apiv1.PageRequest{Limit: pageSize, PageToken: token},
		})
		if err != nil {
			return nil, errors.Wrap(err, errList)
		}
		for _, run := range page.GetScheduledRuns() {
			if live := run.GetConfig().GetName(); live != name {
				if run.GetId() == cr.Status.AtProvider.ID {
					return nil, errors.Errorf(errRenamed, live, name)
				}
				continue
			}
			if run.GetAgent().GetNamespace() != namespace || run.GetAgent().GetName() != agent {
				continue
			}
			if found != nil {
				return nil, errors.Errorf(errDuplicate, name, namespace, agent)
			}
			found = run
		}
		if token = page.GetPage().GetNextPageToken(); token == "" {
			return found, nil
		}
	}
	return nil, errors.New(errPages)
}

// config is the configuration cr declares. A field it leaves out keeps the
// value of live, or gets the default if live is nil. kagent stores the cron
// fields with one space between them.
func config(cr *v1alpha1.Schedule, live *apiv1.ScheduledRunConfig) *apiv1.ScheduledRunConfig {
	p := cr.Spec.ForProvider
	if live == nil {
		live = &apiv1.ScheduledRunConfig{TimeZone: defaultTimeZone, ExecutionTimeout: durationpb.New(defaultTimeout)}
	}
	out := &apiv1.ScheduledRunConfig{
		Name:             meta.GetExternalName(cr),
		Schedule:         strings.Join(strings.Fields(p.Cron), " "),
		TimeZone:         live.GetTimeZone(),
		Prompt:           p.Prompt,
		Paused:           live.GetPaused(),
		ExecutionTimeout: live.GetExecutionTimeout(),
	}
	if p.TimeZone != nil {
		out.TimeZone = *p.TimeZone
	}
	if p.Paused != nil {
		out.Paused = *p.Paused
	}
	if p.ExecutionTimeout != nil {
		out.ExecutionTimeout = durationpb.New(p.ExecutionTimeout.Duration)
	}
	return out
}

// differing names the fields of want that live does not have.
func differing(want, live *apiv1.ScheduledRunConfig) []string {
	var out []string
	for _, field := range []struct {
		name string
		same bool
	}{
		{"cron", want.GetSchedule() == live.GetSchedule()},
		{"executionTimeout", want.GetExecutionTimeout().AsDuration() == live.GetExecutionTimeout().AsDuration()},
		{"paused", want.GetPaused() == live.GetPaused()},
		{"prompt", want.GetPrompt() == live.GetPrompt()},
		{"timeZone", want.GetTimeZone() == live.GetTimeZone()},
	} {
		if !field.same {
			out = append(out, field.name)
		}
	}
	return out
}
