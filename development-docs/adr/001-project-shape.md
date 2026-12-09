# ADR-001: One Crossplane Project in `wxops.cloud`, built with the `crossplane` CLI v2.5.0

## Status

Accepted — 2026-12-03. Amended 2026-12-03: the API's source is a hand-written `definition.yaml`, not SimpleSchema (see below).

## Context

W'xOps Core (archived) had fourteen packages in four API groups with per-package versions; it was hard to read and contribute to.

## Decision

- One Crossplane Project (`crossplane-project.yaml`), one package, no version label until the migration from Core is complete.
- One API group, `wxops.cloud`, shared with every W'xOps project; kinds keep the `X` prefix.
- An API is its hand-written `apis/<plural>/definition.yaml` (the XRD). The `crossplane` CLI v2.5.0 starts everything else — the composition, the
  functions' skeletons — and generates `schemas/`. The target control plane is Crossplane v2.5.0.
- Why not SimpleSchema: `crossplane xrd generate --from simpleschema` always writes a Namespaced XRD with the `crossplane` category and has no CEL rules;
  PerAuth's kinds need cluster scope, the `wxops` category and CEL validation, and `--replace` would overwrite any edit.

## Consequences

One install and one version for users; `schemas/` is never edited by hand and CI fails when it is out of date. The CLI's Project commands are beta.
