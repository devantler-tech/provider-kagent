// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package schedule_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/devantler-tech/provider-kagent/apis/v1alpha1"
	"github.com/devantler-tech/provider-kagent/internal/clients/kagent/apiv1"
	"github.com/devantler-tech/provider-kagent/internal/controller/schedule"
)

// server is a kagent that lists one schedule per page.
type server struct {
	apiv1.ScheduledRunServiceClient
	runs     []*apiv1.ScheduledRun
	requests []string
	writes   []string
	endless  bool
}

func (s *server) ListScheduledRuns(_ context.Context, in *apiv1.ListScheduledRunsRequest, _ ...grpc.CallOption) (*apiv1.ListScheduledRunsResponse, error) {
	if s.endless {
		return &apiv1.ListScheduledRunsResponse{Page: &apiv1.PageResponse{NextPageToken: "more"}}, nil
	}
	at, _ := strconv.Atoi(in.GetPage().GetPageToken())
	out := &apiv1.ListScheduledRunsResponse{Page: &apiv1.PageResponse{}}
	if at < len(s.runs) {
		out.ScheduledRuns = []*apiv1.ScheduledRun{proto.CloneOf(s.runs[at])}
	}
	if at+1 < len(s.runs) {
		out.Page.NextPageToken = strconv.Itoa(at + 1)
	}
	return out, nil
}

func (s *server) CreateScheduledRun(_ context.Context, in *apiv1.CreateScheduledRunRequest, _ ...grpc.CallOption) (*apiv1.CreateScheduledRunResponse, error) {
	if slices.Contains(s.requests, in.GetRequestId()) || in.GetRequestId() == "" {
		return nil, status.Error(codes.AlreadyExists, "request ID was used")
	}
	s.requests = append(s.requests, in.GetRequestId())
	s.writes = append(s.writes, "create")
	run := &apiv1.ScheduledRun{Id: fmt.Sprintf("id-%d", len(s.requests)), Etag: "1", Agent: in.GetAgent(), Config: in.GetConfig()}
	s.runs = append(s.runs, run)
	return &apiv1.CreateScheduledRunResponse{ScheduledRun: run}, nil
}

func (s *server) UpdateScheduledRun(_ context.Context, in *apiv1.UpdateScheduledRunRequest, _ ...grpc.CallOption) (*apiv1.UpdateScheduledRunResponse, error) {
	for _, run := range s.runs {
		if run.GetId() != in.GetScheduledRunId() {
			continue
		}
		if run.GetEtag() != in.GetEtag() {
			return nil, status.Error(codes.Aborted, "the schedule changed")
		}
		s.writes = append(s.writes, "update "+run.GetId())
		run.Config, run.Etag = in.GetConfig(), run.GetEtag()+"1"
		return &apiv1.UpdateScheduledRunResponse{ScheduledRun: run}, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func (s *server) DeleteScheduledRun(_ context.Context, in *apiv1.DeleteScheduledRunRequest, _ ...grpc.CallOption) (*apiv1.DeleteScheduledRunResponse, error) {
	for i, run := range s.runs {
		if run.GetId() == in.GetScheduledRunId() {
			s.writes = append(s.writes, "delete "+run.GetId())
			s.runs = slices.Delete(s.runs, i, i+1)
			return &apiv1.DeleteScheduledRunResponse{ScheduledRun: run}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func resource() *v1alpha1.Schedule {
	cr := &v1alpha1.Schedule{
		ObjectMeta: metav1.ObjectMeta{Namespace: "team", Name: "nightly"},
		Spec: v1alpha1.ScheduleSpec{ForProvider: v1alpha1.ScheduleParameters{
			AgentName: "helper", Cron: "5  0 * * *", TimeZone: new("Europe/Copenhagen"), Prompt: "Do the round.",
			Paused:           new(false),
			ExecutionTimeout: &metav1.Duration{Duration: 4 * time.Hour},
		}},
	}
	meta.SetExternalName(cr, "nightly")
	return cr
}

func run(id, namespace, agent, name string) *apiv1.ScheduledRun {
	return &apiv1.ScheduledRun{
		Id: id, Etag: "1", Agent: &apiv1.ResourceReference{Namespace: namespace, Name: agent},
		Config: &apiv1.ScheduledRunConfig{
			Name: name, Schedule: "5 0 * * *", TimeZone: "Europe/Copenhagen", Prompt: "Do the round.",
			ExecutionTimeout: durationpb.New(4 * time.Hour),
		},
	}
}

func observe(t *testing.T, s *server, cr *v1alpha1.Schedule) (managed.TypedExternalClient[*v1alpha1.Schedule], managed.ExternalObservation) {
	t.Helper()
	e := schedule.NewExternal(s)
	o, err := e.Observe(t.Context(), cr)
	if err != nil {
		t.Fatal(err)
	}
	return e, o
}

func TestAMissingScheduleIsCreatedOnce(t *testing.T) {
	// Another namespace, Agent and name are not this schedule.
	s := &server{runs: []*apiv1.ScheduledRun{
		run("a", "other", "helper", "nightly"), run("b", "team", "other", "nightly"), run("c", "team", "helper", "other"),
	}}
	cr := resource()
	e, o := observe(t, s, cr)
	if o.ResourceExists {
		t.Fatal("a schedule of another namespace, Agent or name was taken for this one")
	}
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	got := s.runs[3]
	if got.GetConfig().GetSchedule() != "5 0 * * *" || got.GetAgent().GetNamespace() != "team" {
		t.Errorf("created %v", got)
	}
	if _, o = observe(t, s, cr); !o.ResourceExists || !o.ResourceUpToDate || cr.Status.AtProvider.ID != "id-1" {
		t.Errorf("after its creation: %+v, %+v", o, cr.Status.AtProvider)
	}
	// After it is deleted by hand, creating it again must not repeat a request
	// that kagent would answer with the deleted schedule.
	s.runs = s.runs[:3]
	e, _ = observe(t, s, cr)
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
}

func TestAnExistingScheduleIsAdoptedWithItsID(t *testing.T) {
	s := &server{runs: []*apiv1.ScheduledRun{run("a", "team", "other", "x"), run("kept", "team", "helper", "nightly")}}
	cr := resource()
	if _, o := observe(t, s, cr); !o.ResourceExists || !o.ResourceUpToDate || cr.Status.AtProvider.ID != "kept" {
		t.Errorf("%+v, %+v", o, cr.Status.AtProvider)
	}
	if len(s.writes) != 0 {
		t.Errorf("observing wrote %v", s.writes)
	}
}

func TestEveryFieldIsComparedAndCorrected(t *testing.T) {
	for field, change := range map[string]func(*apiv1.ScheduledRunConfig){
		"cron":             func(c *apiv1.ScheduledRunConfig) { c.Schedule = "6 0 * * *" },
		"executionTimeout": func(c *apiv1.ScheduledRunConfig) { c.ExecutionTimeout = nil },
		"paused":           func(c *apiv1.ScheduledRunConfig) { c.Paused = true },
		"prompt":           func(c *apiv1.ScheduledRunConfig) { c.Prompt = "Do something else." },
		"timeZone":         func(c *apiv1.ScheduledRunConfig) { c.TimeZone = "UTC" },
	} {
		t.Run(field, func(t *testing.T) {
			live := run("kept", "team", "helper", "nightly")
			change(live.GetConfig())
			s := &server{runs: []*apiv1.ScheduledRun{live}}
			cr := resource()
			e, o := observe(t, s, cr)
			if o.ResourceUpToDate || o.Diff != field || !slices.Equal(cr.Status.AtProvider.Differs, []string{field}) {
				t.Fatalf("%+v, %+v", o, cr.Status.AtProvider)
			}
			if _, err := e.Update(t.Context(), cr); err != nil {
				t.Fatal(err)
			}
			if _, o = observe(t, s, cr); !o.ResourceUpToDate || cr.Status.AtProvider.ID != "kept" || cr.Status.AtProvider.Differs != nil {
				t.Errorf("after the update: %+v, %+v", o, cr.Status.AtProvider)
			}
		})
	}
}

// pausedByHand is a server whose schedule somebody paused, and its resource.
func pausedByHand() (*server, *v1alpha1.Schedule) {
	live := run("kept", "team", "helper", "nightly")
	live.Config.Paused = true
	return &server{runs: []*apiv1.ScheduledRun{live}}, resource()
}

func TestAFieldLeftOutKeepsItsLiveValue(t *testing.T) {
	s, cr := pausedByHand()
	p := &cr.Spec.ForProvider
	p.TimeZone, p.Paused, p.ExecutionTimeout = nil, nil, nil
	if _, o := observe(t, s, cr); !o.ResourceUpToDate {
		t.Fatalf("adopting would change %s", o.Diff)
	}
	// An update of another field must send the live values along.
	p.Prompt = "Do something else."
	e, _ := observe(t, s, cr)
	if _, err := e.Update(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	got := s.runs[0].GetConfig()
	if !got.GetPaused() || got.GetTimeZone() != "Europe/Copenhagen" || got.GetExecutionTimeout().AsDuration() != 4*time.Hour || got.GetPrompt() != p.Prompt {
		t.Errorf("the update left %v", got)
	}
	p.Paused = new(false)
	if _, o := observe(t, s, cr); o.Diff != "paused" {
		t.Errorf("paused: false would change %q", o.Diff)
	}
}

func TestANewScheduleGetsTheDefaults(t *testing.T) {
	s, cr := &server{}, resource()
	p := &cr.Spec.ForProvider
	p.TimeZone, p.Paused, p.ExecutionTimeout = nil, nil, nil
	e, _ := observe(t, s, cr)
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	got := s.runs[0].GetConfig()
	if got.GetPaused() || got.GetTimeZone() != "UTC" || got.GetExecutionTimeout().AsDuration() != 15*time.Minute {
		t.Errorf("created %v", got)
	}
}

func TestAChangedNameIsRefused(t *testing.T) {
	for where, rename := range map[string]func(*server, *v1alpha1.Schedule){
		"in the annotation":  func(_ *server, cr *v1alpha1.Schedule) { meta.SetExternalName(cr, "renamed") },
		"to that of another": func(_ *server, cr *v1alpha1.Schedule) { meta.SetExternalName(cr, "other") },
		"in kagent":          func(s *server, _ *v1alpha1.Schedule) { s.runs[1].Config.Name = "renamed" },
		"in kagent, then replaced": func(s *server, _ *v1alpha1.Schedule) {
			s.runs[1].Config.Name = "renamed"
			s.runs[0].Config.Name = "nightly"
		},
	} {
		t.Run(where, func(t *testing.T) {
			s, cr := &server{runs: []*apiv1.ScheduledRun{run("b", "team", "helper", "other"), run("kept", "team", "helper", "nightly")}}, resource()
			observe(t, s, cr)
			rename(s, cr)
			if _, err := schedule.NewExternal(s).Observe(t.Context(), cr); err == nil || !strings.Contains(err.Error(), "make them the same again") {
				t.Fatalf("got %v", err)
			}
			// Undoing the change on either side is enough.
			meta.SetExternalName(cr, s.runs[1].GetConfig().GetName())
			if _, o := observe(t, s, cr); !o.ResourceUpToDate || cr.Status.AtProvider.ID != "kept" {
				t.Errorf("after undoing it: %+v, %+v", o, cr.Status.AtProvider)
			}
		})
	}
}

func TestAnUpdateDoesNotOverwriteALaterChange(t *testing.T) {
	s, cr := pausedByHand()
	e, _ := observe(t, s, cr)
	s.runs[0].Etag = "changed since"
	if _, err := e.Update(t.Context(), cr); status.Code(unwrap(err)) != codes.Aborted {
		t.Errorf("got %v", err)
	}
}

func TestTwoSchedulesOfOneNameAreRefused(t *testing.T) {
	s := &server{runs: []*apiv1.ScheduledRun{run("a", "team", "helper", "nightly"), run("b", "team", "helper", "nightly")}}
	if _, err := schedule.NewExternal(s).Observe(t.Context(), resource()); err == nil || !strings.Contains(err.Error(), "several schedules") {
		t.Errorf("got %v", err)
	}
}

func TestAnUnfinishedListIsAnErrorAndNotAMissingSchedule(t *testing.T) {
	if _, err := schedule.NewExternal(&server{endless: true}).Observe(t.Context(), resource()); err == nil {
		t.Error("an endless list was read as a missing schedule")
	}
}

func TestDeleteRemovesOnlyThisSchedule(t *testing.T) {
	s := &server{runs: []*apiv1.ScheduledRun{run("a", "other", "helper", "nightly"), run("b", "team", "helper", "nightly")}}
	cr := resource()
	e, _ := observe(t, s, cr)
	for range 2 {
		// The second delete finds it gone, which is fine.
		if _, err := e.Delete(t.Context(), cr); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(s.writes, []string{"delete b"}) || len(s.runs) != 1 {
		t.Errorf("wrote %v", s.writes)
	}
}

func unwrap(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}

func TestAScheduleThatDisappearsIsNotReady(t *testing.T) {
	s, cr := &server{}, resource()
	cr.SetConditions(xpv2.Available())
	observe(t, s, cr)
	if got := cr.GetCondition(xpv2.TypeReady); got.Status != corev1.ConditionFalse {
		t.Errorf("Ready is %s", got.Status)
	}
}
