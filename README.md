# provider-kagent

`provider-kagent` lets you declare when [kagent](https://kagent.dev) runs its agents, as Kubernetes
resources. It is for people who run [Crossplane](https://crossplane.io/), a Kubernetes add-on that
keeps external systems in line with resources you declare, and who want their agents' schedules in
Git. kagent itself keeps schedules in its database, where only its UI and API change them.

```yaml
apiVersion: kagent.m.crossplane.io/v1alpha1
kind: Schedule
metadata:
  name: restart-check
  namespace: agents
spec:
  forProvider:
    agentName: helper
    cron: 0 * * * *
    prompt: Find out why pods restarted in the last hour.
```

[`examples/schedule.yaml`](examples/schedule.yaml) also sets a time zone and a timeout.

## Install

You need a Kubernetes cluster with Crossplane v2 and kagent 1.1 or later. Download
[`examples/install.yaml`](examples/install.yaml), check the address of kagent's API in it, and
apply it:

```sh
curl -fsSLO https://raw.githubusercontent.com/devantler-tech/provider-kagent/main/examples/install.yaml
kubectl apply -f install.yaml
kubectl get providers.pkg.crossplane.io provider-kagent
```

The provider is ready when `INSTALLED` and `HEALTHY` are `True`. You can
[check the package](#check-the-package-first) before you apply the file.

The example sets `--plaintext`, because kagent serves its API without TLS. Prompts then travel
unencrypted, so use it only where you trust the network between the pods, for example because the
cluster encrypts pod traffic. If you put TLS in front of kagent, remove the flag.

There is no `ProviderConfig`. The provider calls kagent without credentials, as kagent's default
installation expects, so the network must decide who reaches kagent's API. If your installation
requires sign-in, the provider cannot use it yet.

### Check the package first

Every release is signed by this repository's
[publishing workflow](.github/workflows/publish-provider-package.yml). With
[Cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 3 you can check that before
you apply the file. The commands read the version from the file you downloaded:

```sh
VERSION=$(sed -n 's/^ *package: .*provider-kagent:\(v[0-9.]*\)$/\1/p' install.yaml)
cosign verify \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity "https://github.com/devantler-tech/provider-kagent/.github/workflows/publish-provider-package.yml@refs/tags/$VERSION" \
  "ghcr.io/devantler-tech/provider-kagent:$VERSION"
```

Cosign prints the package's `docker-manifest-digest` when the signature is right. It stops with an
error when the package was signed by anything else, also by another release of this provider. To
install exactly the package you checked, put `@` and that digest after the version in
`install.yaml`.

## Use

Apply a `Schedule` in the namespace of the `Agent` it runs. Whoever may create `Schedule`s in a
namespace can run every `Agent` there, with any prompt.

- **Name.** kagent shows the schedule under the resource's name. To use another, set the
  `crossplane.io/external-name` annotation when you create it. Do not change it later, here or in
  kagent's UI. The provider then changes nothing and reports it until both names are the same again.
- **Existing schedules.** A schedule that already has that name and Agent is taken over. It keeps
  its ID and its past runs. [Preview the comparison](#preview-an-existing-schedule) first.
- **Settings you leave out.** Without `paused`, `timeZone` or `executionTimeout`, a schedule that
  exists keeps the value it has, so a paused one stays paused. A new one runs, in UTC, for at most
  15 minutes.
- **Changes made by hand.** The provider compares every schedule every five minutes and corrects it.
- **Pause.** Set `paused: true`. No new scheduled run starts, and a run in progress goes on. To start
  it again, set `paused: false`. Only removing the line leaves it paused.
- **Another Agent.** `agentName` cannot change, because kagent never moves a schedule. Create a new
  `Schedule` with another name and delete the old one.
- **Delete.** Deleting the `Schedule` deletes it in kagent too. To keep it there, first set
  `spec.managementPolicies` to `["Observe", "Create", "Update"]`.
- **One name, one `Schedule`.** If someone replaces the schedule in kagent with another of that name,
  the provider manages the new one. Two `Schedule`s with the same external name and Agent would undo
  each other's changes, so never create a second one.

If kagent has two schedules with one name for the same Agent, the provider changes neither and
reports it. Delete one in kagent's UI.

`kubectl explain schedule.spec.forProvider --api-version=kagent.m.crossplane.io/v1alpha1`
describes every field.

### Preview an existing schedule

Suppose kagent already has a `morning-report` schedule for the `helper` Agent in `agents`.
Match its schedule name, Agent and namespace, then use `Observe` to compare your proposed settings
before giving Crossplane permission to change the schedule. If a Crossplane `Schedule` already
points to it, set `spec.managementPolicies` on that same resource and keep its name and any
`crossplane.io/external-name` annotation.

For a schedule with no Crossplane resource yet, save this as `schedule-preview.yaml`.

```yaml
apiVersion: kagent.m.crossplane.io/v1alpha1
kind: Schedule
metadata:
  name: morning-report
  namespace: agents
spec:
  managementPolicies: ["Observe"]
  forProvider:
    agentName: helper
    cron: "0 7 * * 1-5"
    timeZone: Europe/Copenhagen
    prompt: Summarize what happened in the cluster since yesterday.
    executionTimeout: 1h
```

Apply the manifest with `kubectl apply -f schedule-preview.yaml`. After the provider reconciles it,
read the conditions, kagent's schedule ID and the names of the differing fields.

```sh
kubectl -n agents get schedules.kagent.m.crossplane.io morning-report \
  -o 'jsonpath=Ready={.status.conditions[?(@.type=="Ready")].status}
Synced={.status.conditions[?(@.type=="Synced")].status}
ID={.status.atProvider.id}
Differs={.status.atProvider.differs[*]}
'
```

With `Ready=True`, `Synced=True` and a populated ID, an empty `Differs=` means the declared settings
match. `Differs=cron` means the cron field differs. Before the first observation, `Ready` and `ID`
may be blank. A missing match gives `Ready=False` and a blank ID. If `Synced=False`, wait for a
successful reconciliation before using the comparison.

### Allow updates to the observed schedule

When the preview shows the schedule you want and the differences you intend to apply, give the
same `Schedule` permission to update it. In GitOps, set `managementPolicies: [Observe, Update]`
in the existing manifest and reconcile it. For the preview you applied with `kubectl`, run:

```sh
kubectl -n agents patch schedules.kagent.m.crossplane.io morning-report --type merge \
  --patch '{"spec":{"managementPolicies":["Observe","Update"]}}'
```

The provider reconciles the declared fields on the existing schedule, keeping its ID and run
history. Repeat the preview's status command. Expect the same ID with `Ready=True`, `Synced=True`
and an empty `Differs=`. With this policy, a missing schedule stays missing and deleting the
Crossplane resource leaves the schedule in kagent.

To return to read-only observation, set `managementPolicies: [Observe]` again on that resource:

```sh
kubectl -n agents patch schedules.kagent.m.crossplane.io morning-report --type merge \
  --patch '{"spec":{"managementPolicies":["Observe"]}}'
```

For GitOps, make the same change in the manifest. Returning to observation keeps any settings
already applied in kagent.

## Maintainer and integration help

[Devantler Tech](https://devantler.tech/about/) maintains this provider. For help connecting kagent
schedules to your systems, see its [systems integration service](https://devantler.tech/integrations/).

## Contribute

[`AGENTS.md`](AGENTS.md) describes the layout, the rules the code keeps and the checks to run.

## Report a bug

Open an [issue](https://github.com/devantler-tech/provider-kagent/issues). Report a vulnerability
[privately](https://github.com/devantler-tech/provider-kagent/security/advisories/new) instead.

## License

Apache 2.0, see [`LICENSE`](LICENSE).
