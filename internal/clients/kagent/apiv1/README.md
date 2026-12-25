# kagent API client

`common.pb.go`, `scheduled_runs.pb.go` and `scheduled_runs_grpc.pb.go` are unchanged
copies of the generated files in `go/api/gen/kagent/api/v1` of
[kagent v1.1.1](https://github.com/kagent-dev/kagent/tree/v1.1.1), under its Apache 2.0
license. They are copied because kagent's Go module requires versions of the Kubernetes
libraries that this provider does not use. To update them, copy the files of a newer
kagent release and change the version here.
