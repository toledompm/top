# Contract: ServiceSpec

The declarative desired-state definition of one workload. Lives in the
platform Git repo at `<namespace>/<name>.yaml`. The Reconciler converges the
host to the set of ServiceSpecs at the pinned revision. See ADR-0004 for
semantics and rationale.

## Rules

- **Strict parsing**: unknown fields are a validation error (typos must fail
  loudly). `apiVersion`/`kind` are required and versioned.
- **Immutable identity**: `metadata.name` + `metadata.namespace` map 1:1 to
  the Dokku app `<namespace>-<name>`; renaming = destroy + create (drift-prune
  rules apply). `metadata.namespace` is authoritative; a first-level
  directory is only a convenience default when it is omitted.
- **Immutable deploys**: `source` is a docker image reference — tag
  (digest recommended) — deployed via `git:from-image`; there is no
  other deploy identity (ADR-0017). Mutable references
  (`latest`, branch names) are allowed but produce a validation *warning* in
  `topctl diff` output.
- **No secret values**: `env` holds plain values only; anything sensitive is
  a `secretRefs` entry resolved from the host secret store (ADR-0008).
- **Defaults are explicit in docs**: omitted fields take the defaults below
  and `topctl diff` shows the effective (defaulted) spec.
- **`spec.args[]` is fingerprint-covered** (approved 2026-11-04, owner
  verdict R1; implementation pending — T-411): a change limited to
  `spec.args[]` is a whole-service change in the fingerprint, so the plan
  emits an update and the container redeploys — like any other spec field,
  never a silent no-op.
- **`spec.storage[].readOnly` is fail-safe pre-adapter** (approved
  2026-11-04, owner verdict R2; implementation pending — T-412): spec
  parsing/validation accepts it now (fragmenting the contract later is
  worse); until Dokku exposes a mounted-read-only flag the adapter does not
  enforce, the apply op record carries a WARN detail documenting the manual
  `docker-options:add <app> ...:ro` interim (T-403 template-note
  convention).

## Field summary (v0)

| Field | Type | Default | Notes |
| --- | --- | --- | --- |
| `apiVersion` | string | — | `top/v1alpha1` only |
| `kind` | string | — | `Service` only |
| `metadata.name` | string | — | `[a-z0-9-]`, ≤48 chars |
| `metadata.namespace` | string | `default` | `core`/`observability` reserved |
| `spec.source.image` | string | — | registry path (image deploy) |
| `spec.source.tag` / `digest` | string | — | exactly one |
| `spec.source.build` | — | — | **DROPPED** (ADR-0017): parsing it is a validation error — TOP deploys docker tags only |
| `spec.ports[]` | list | `[]` | `name`, `containerPort`, `hostPort?` (discouraged) |
| `spec.routing.mode` | enum | `none` | `proxy` (dokku nginx + domains) \| `internal` (container network only) \| `none` |
| `spec.routing.domains[]` | list | `[]` | required when `proxy` |
| `spec.healthcheck.http/tcp/exec` | object | — | **advisory** (ADR-0017): parsed, not deployment-gating — deploys are gated by Dokku's default check (the declared container port accepting connections) |
| `spec.storage[]` | list | `[]` | `name`, `mountPath`, `size` (advisory) → dokku storage; `readOnly` (bool, default `false`) requests a read-only host bind for that entry (R2, 2026-11-04) |
| `spec.args[]` | list of string | `[]` | extra container entrypoint arguments (e.g. Prometheus retention flags), appended verbatim (R1, 2026-11-04) |
| `spec.env` | map | `{}` | plain values |
| `spec.secretRefs[]` | list | `[]` | names resolved via the configured `SecretProvider` (host-file store in v0; Vault-style providers later — ADR-0008) → injected as env |
| `spec.dependsOn[]` | list | `[]` | intra-namespace ordering hints |
| `spec.rollout.maxUnavailable` | int | `0` | `0` = require zero-downtime checks to pass |
| `spec.restartPolicy` | enum | `always` | maps to dokku ps:restart-policy |
| `spec.resources.limits.cpu/memory` | string | — | optional; maps to dokku resource plugin |

## Illustrative example (fictional, from a platform repo)

`observability/prometheus.yaml`:

```yaml
apiVersion: top/v1alpha1
kind: Service
metadata:
  name: prometheus
  namespace: observability
spec:
  source:
    image: docker.io/prom/prometheus
    digest: sha256:0123456789abcdef…   # fictional
  ports:
    - { name: http, containerPort: 9090 }
  routing:
    mode: internal                      # reachable by grafana over the docker network
  healthcheck:
    http: { path: /-/healthy, port: http }
    intervalSeconds: 30
  storage:
    - { name: data, mountPath: /prometheus, size: 2Gi }
  env:
    TZ: UTC
  restartPolicy: always
```

`core/top-controller.yaml` exists in the same repo — TOP's own spec is just a
Service (with `metadata.annotations.top/special: bootstrap` marking the
human-gated self-update from ADR-0005).

## Validation errors (examples)

- `spec.source.build` → error (dropped, ADR-0017).
- `routing.mode: proxy` with empty `domains` → error.
- `secretRefs` entry not resolvable by the configured secret provider →
  error at apply time (warning at diff time, since the provider is
  authoritative).
- Namespace `core` used by a repo not flagged as the platform repo → error
  (protects against tenant repos claiming platform namespaces).

## Lifecycle

Created/updated via Git merge → next reconciliation (webhook-triggered,
polled, or manual). Deleted from repo → orphaned; removed only via explicit
`topctl reconcile --prune` (never for `core`, ADR-0004).
