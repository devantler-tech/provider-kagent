# AGENTS.md: provider-kagent

This is the **canonical** instructions file for AI agents in this repo; `CLAUDE.md` points here. The
monorepo's root [`AGENTS.md`](https://github.com/devantler-tech/monorepo/blob/main/AGENTS.md) holds
the **shared engineering contract** (PR and commit conventions, trust gate, guardrails). The rules
below are specific to this repo.

## What this repo is

A native [Crossplane](https://crossplane.io) provider for [kagent](https://kagent.dev). It manages
one namespaced kind, `Schedule`, in `kagent.m.crossplane.io/v1alpha1`: a scheduled run of a kagent
Agent. kagent keeps schedules in its database, and its maintainers closed their own proposal for a
schedule resource (kagent-dev/kagent pull request 3360). If kagent ever ships one, move to it and
archive this repo.

It is hand-written Go on [crossplane-runtime](https://github.com/crossplane/crossplane-runtime) v2,
without Upjet or Terraform.

| Path                                           | Contents                                                             |
|------------------------------------------------|----------------------------------------------------------------------|
| `apis/v1alpha1/schedule_types.go`              | the kind: fields and validation                                      |
| `apis/v1alpha1/zz_generated.*`, `package/crds` | **generated** by `make generate`                                     |
| `internal/controller/schedule`                 | the controller                                                       |
| `internal/clients/kagent/apiv1`                | kagent's own generated gRPC client, copied unchanged; see its README |
| `cmd/provider`                                 | the binary: `--server`, `--plaintext`                                |
| `examples`                                     | the install manifest and a `Schedule`                                |
| `build`                                        | the `crossplane/build` submodule                                     |

## Behaviour that must not regress

- **A schedule is found by name, namespace and Agent on every reconcile.** So an existing schedule is
  adopted with its ID and its runs, and a create whose answer was lost finds the schedule instead of
  making a second one. The ID in the status only detects a changed name, which is an error: kagent
  allows duplicate names, so a rename could not be made safe.
- **An adopted schedule has its ID in the status after the first reconcile.** The default finalizer of
  crossplane-runtime would drop it until the next poll, so the controller has its own.
- **A field that the spec leaves out is never changed.** Only a new schedule gets the defaults.
- **Two matches are an error, and so is a list that does not end.** Neither may read as "missing",
  which would create another schedule.
- **Each create has a request ID of its own.** kagent answers a repeated ID with the schedule it
  made then, even after that one was deleted.
- **An update sends the etag that Observe read,** so it never overwrites a later change.
- **The Agent is always in the `Schedule`'s own namespace,** so RBAC on `Schedule`s decides which
  Agents someone can run.
- **Management policies have no flag to turn them off.** Without them the reconciler would write for
  an Observe-only `Schedule`.
- **The prompt is never in the status, events or errors.** Drift names fields, not values.

The tests in `internal/controller/schedule` guard the first six.

## Validate before every PR

```sh
make submodules
make generate   # then: git status must be clean
go vet ./... && go test ./...
make lint
```

CI also validates `examples/` against a throwaway API server, installs the package on a kind cluster
and builds it. Never hand-edit generated files.

## Maintenance

The roadmap is this repo's GitHub Issues.

- **Track kagent.** On each kagent release, compare `scheduled_runs.proto`, `common.proto` and the
  scheduled run service with the version in `internal/clients/kagent/apiv1/README.md`, and copy the
  generated files again when they changed.
- **Dependencies.** crossplane-runtime, crossplane/apis and controller-tools move together;
  regenerate after bumping them and check the CRD diff.
- **Releases.** The release workflow publishes and signs the package at
  `ghcr.io/devantler-tech/provider-kagent`.
- **Upbound Marketplace.** On a release tag, `UPBOUND_MARKETPLACE_PUBLISHING=true` enables a copy to
  `xpkg.upbound.io/devantler-tech/provider-kagent` after GHCR signing succeeds. Before enabling the
  copy, confirm that the destination exists and the approved release robot can write to it. Use the
  next ordinary release tag for the first copy. Install from GHCR and verify the tag-bound signature there.
