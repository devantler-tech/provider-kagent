// SPDX-FileCopyrightText: 2026 The devantler-tech Authors and The Crossplane Authors
//
// SPDX-License-Identifier: Apache-2.0

package schedule_test

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/devantler-tech/provider-kagent/internal/clients/kagent/apiv1"
	"github.com/devantler-tech/provider-kagent/internal/controller/schedule"
)

// overGRPC serves the fake kagent on a real gRPC connection.
type overGRPC struct {
	apiv1.UnimplementedScheduledRunServiceServer
	fake *server
}

func (o overGRPC) ListScheduledRuns(ctx context.Context, in *apiv1.ListScheduledRunsRequest) (*apiv1.ListScheduledRunsResponse, error) {
	return o.fake.ListScheduledRuns(ctx, in)
}

func (o overGRPC) CreateScheduledRun(ctx context.Context, in *apiv1.CreateScheduledRunRequest) (*apiv1.CreateScheduledRunResponse, error) {
	return o.fake.CreateScheduledRun(ctx, in)
}

func (o overGRPC) UpdateScheduledRun(ctx context.Context, in *apiv1.UpdateScheduledRunRequest) (*apiv1.UpdateScheduledRunResponse, error) {
	return o.fake.UpdateScheduledRun(ctx, in)
}

func (o overGRPC) DeleteScheduledRun(ctx context.Context, in *apiv1.DeleteScheduledRunRequest) (*apiv1.DeleteScheduledRunResponse, error) {
	return o.fake.DeleteScheduledRun(ctx, in)
}

func TestAScheduleLivesItsLifeOverGRPC(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fake, srv := &server{}, grpc.NewServer()
	apiv1.RegisterScheduledRunServiceServer(srv, overGRPC{fake: fake})
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	e := schedule.NewExternal(apiv1.NewScheduledRunServiceClient(conn))

	cr := resource()
	expect := func(exists, upToDate bool) {
		t.Helper()
		o, err := e.Observe(t.Context(), cr)
		if err != nil || o.ResourceExists != exists || o.ResourceUpToDate != upToDate {
			t.Fatalf("got %+v, %v", o, err)
		}
	}
	expect(false, false)
	if _, err := e.Create(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	expect(true, true)
	cr.Spec.ForProvider.Paused = new(true)
	expect(true, false)
	if _, err := e.Update(t.Context(), cr); err != nil {
		t.Fatal(err)
	}
	expect(true, true)
	for range 2 {
		if _, err := e.Delete(t.Context(), cr); err != nil {
			t.Fatal(err)
		}
	}
	expect(false, false)
}
