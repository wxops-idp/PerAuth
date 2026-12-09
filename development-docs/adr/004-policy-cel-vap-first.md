# ADR-004: `XPolicy` templates are CEL, rendered as ValidatingAdmissionPolicy first

## Status

Accepted — 2026-12-03. Amended 2026-12-03 with what VAP could not carry over from Core, and again the same day: the Kyverno engine is built (below).

## Context

Core rendered Kyverno policies; Kyverno is an extra dependency and a webhook that must stay available under `failurePolicy: Fail`.

## Decision

Each template is written once in CEL and rendered, by `engine`, as a ValidatingAdmissionPolicy and its binding (`vap`, the default) or as a Kyverno
`ValidatingPolicy` (`kyverno`, Kyverno 3.9.2 / v1.19, installed by `make kyverno`). The Kyverno engine adds the templates VAP cannot express:

- `owner-stamp` mutates — rendered as a Kyverno `MutatingPolicy`;
- `sa-guard` reads the namespace's ServiceAccounts at admission (`resource.List`), which VAP cannot do.

VAP's CEL has no clock, so on `vap` a temporary exemption is decided when the function renders, and the function asks to run again at `until`: it ends
at the first reconcile after `until`, not to the second. On `kyverno` it is checked against Kyverno's `time.now()` on every request.

Core's `env-gate` on an application's own environment guarded `XApp` and `XDatabase`; it belongs to DARPlane now.

## Consequences

On `vap`, no webhook and no extra dependency: the API server evaluates every policy itself, so `failurePolicy: Fail` never waits on another service.
Seven of Core's nine templates run on VAP; all nine run on Kyverno, which then must be kept available. The e2e tests run every row on both engines.
