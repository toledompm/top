# 0017 — Deployment source: docker tags only

- Status: **accepted** (2026-11-29, owner decision; supersedes the
  source-build and archive-deploy parts of ADR-0002)
- Date: 2026-11-29
- Deciders: owner (+ advising agents)
- Needs explicit approval: no (owner-directed)

## Context

TOP's deploy model grew three source shapes:

1. **Image deploy** — `dokku git:from-image <app> <registry/image:tag>`,
   the intended steady state (ADR-0002). Deploy identity: the image
   reference, which dokku records (`git:report` source-image,
   `apps:report` deploy-source-metadata).
2. **Source build** — `dokku git:sync --build-if-changes` against a git
   repo/SHA (T-303). Never shipped: the reconciler reported it as a
   contained failure and no fleet ever used it.
3. **Archive deploy** — `git:from-archive` with a synthesized tar
   (Dockerfile `FROM <image>` + `app.json` carrying the spec's
   healthchecks; ADR-0002 amendment A1). Designed to give image
   deployments explicit checks; deployed by TOP v0.1.6–v0.1.9.

The archive path's cost was invisible in design and brutal in practice:

- A tar deploy's identity in dokku is a **git commit sha**, not an image
  reference — `git:report` source-image is *empty by construction*. Every
  layer above it (plan revision vocabulary, readiness gate, self-deploy
  bookkeeping) had to grow sha-vs-ref special cases: the archive
  fingerprint (`TOP_ARCHIVE_SHA256`), the readiness waiver, the phantom
  `~revision: <sha> → <image-ref>` line on every reconcile for every
  tar-sourced app. Each special case shipped a live incident
  (media-server 2026-11-14/15/29): contested nginx listeners from
  convergence divergence, readiness gates that could never pass,
  conversion deploys re-driven by plan noise.
- Archive builds re-resolve registry metadata on every conversion
  attempt, adding a flaky network dependency to every deploy that a
  plain `git:from-image` (local-tag skip, `--force` discipline) does not
  have.
- The tar deploy source **converts the app**: after one archive deploy,
  dokku reports deploy source `tar` forever, so the "temporary" archive
  path permanently changes the host state it was meant to be incidental
  to.
- The alternative healthcheck semantics (per-app check patience,
  `wait-to-retire` handling) interact with dokku's zero-downtime overlap
  in ways that break single-instance stateful apps anyway (prometheus's
  TSDB flock, media-server 2026-11-29) — explicit per-path checks buy
  little for homelab fleets and cost the whole sha model.

## Decision

**TOP supports exactly one deployment source: a docker image reference —
tag or digest — deployed via `dokku git:from-image`.** Everything else
goes:

- **Source builds are dropped.** `source.build` is removed from the
  ServiceSpec; parsing it is a validation error ("dropped, ADR-0017").
  The `git:sync` seam (T-303) is dead, not deferred.
- **The archive deploy path is dropped.** No synthesized tar, no
  `git:from-archive`, no app.json synthesis for image services, no
  `TOP_ARCHIVE_SHA256` fingerprint, no readiness waiver for tar apps.
  `TOP_ARCHIVE_SHA256` keys left on converted hosts are converged away
  (unset like any spec-dropped env key).
- **There is no revision vocabulary.** A deployment's identity is its
  image reference and nothing else. The plan's deploy-drift rule is:
  *the observed deploy source must be `docker-image` whose metadata
  equals the spec's image reference; anything else — including a
  tar-sourced app, an unresolvable deploy source, or a different ref —
  is deploy drift, converged by one `git:from-image`.* No git sha is
  ever read, stored, compared, or displayed as deploy state.
- **Spec `healthcheck` fields become advisory.** They are parsed (no
  breaking spec change for existing fleets) and documented as not
  deployment-gating: deploys are gated by dokku's default check (the
  declared container port accepting connections). This is ADR-0002's
  fallback clause ("fall back to Dokku default checks"), made
  permanent. A future ADR may reintroduce explicit checks through a
  mechanism that does not fork the deploy-identity model.
- **Migration of tar-sourced hosts** (the media-server fleet:
  controller, cadvisor, node-exporter): the next reconcile after
  upgrade sees deploy source ≠ docker-image and converts each app back
  with one `git:from-image`. The controller's own conversion rides the
  usual human-gated `topctl deploy`. Rolling back to an image tag
  restores dokku's default check semantics — for single-instance
  stateful apps (prometheus) the pre-existing overlap constraint
  (ADR-0017 consequences) is unchanged by this decision.

## Alternatives considered

- **Keep the archive path, fix the revision vocabulary** — make the plan
  fingerprint-aware. Rejected: the fingerprint value is unreadable under
  ADR-0008 (no value reads), so the plan can never honestly converge;
  every alternative was a special case in the sha model we already had
  to patch four times (readiness waiver, resources semantic compare,
  secretRef key-presence, ports effectiveHost). The sha vocabulary is
  the disease.
- **Keep archive deploys only for the controller's self-update** —
  rejected: same sha vocabulary, two deploy paths to keep converged,
  and the controller is the app least able to afford novel deploy
  behavior.
- **Source builds via git:sync (finish T-303)** — rejected: no fleet
  ever used it; building on the host re-introduces toolchain/network
  variance into deploy identity; ADR-0002's image-pinning rationale
  already argued tags are the natural GitOps identity.

## Rationale and trade-offs

- **One identity, zero conversions of meaning.** Dokku reports the
  image ref for `git:from-image` apps; TOP compares refs to refs. The
  entire class of sha/ref mismatches — four shipped incidents — becomes
  unrepresentable.
- **Checks regress from explicit paths to port-open.** Accepted: for a
  homelab fleet, the deployment-gating value of HTTP-path checks is
  small against the cost of the tar model; and the wrong-path incident
  (node-exporter's `/-/healthy` 404, 2026-11-15) shows explicit checks
  also *fail deploys on spec typos*, which is power without safety.
- **git:from-archive capability is lost.** Never needed by any fleet
  besides the checks synthesis itself.
- **Breaking spec change** (`source.build` rejected): no fleet used it;
  semver-minor is not owed pre-1.0.

## Consequences

- ServiceSpec: `source` carries exactly `image` + (`tag` XOR `digest`);
  `source.build` is a validation error citing ADR-0017. `healthcheck`
  parses but is advisory (documented in service-spec.md).
- Adapter: `DeployImage`/`deploy()` keep the documented skip rules
  (identical image + running ⇒ skip; `--force` only on observed
  mutable-tag movement). `deployArchive`, `buildChecksArchive`,
  `applyCheckTimings`, the fingerprint key, and the StdinRunner
  dependency in the deploy path are removed. `StdinRunner` remains
  (other callers: the install bootstrap's archive path, if any, is
  reduced to the same image rule).
- Plan: `revision` change fires when (deploy source ≠ docker-image) OR
  (metadata ≠ desired reference). No sha appears in any From/To value.
- Readiness: `deployed && running && last build not failed && observed
  image == desired reference`. No waiver.
- Docs: ADR-0002 gets a superseded-by note for its source-build and
  archive sections; service-spec.md and the reconciler README drop the
  build/archive vocabulary.
- Host migration: one image-deploy per tar-sourced app on the next
  reconcile; zero data impact (no state lives in the deploy source).

## Open questions

- Should `spec.healthcheck` be REMOVED outright in a future spec major
  (it is dead vocabulary while advisory)? Left open — no churn now.
- Should TOP later offer a stop-then-start deploy mode for single-
  instance stateful apps (prometheus's TSDB flock)? Independent of this
  decision; tracked separately.
