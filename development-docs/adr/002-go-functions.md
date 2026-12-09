# ADR-002: Logic in Go embedded functions, not KCL

## Status

Accepted — 2026-12-03. Amended 2026-12-03: one function per domain, not per kind.

## Context

Core's KCL was untyped, embedded into compositions by a sync step, and hard to debug; only snapshot tests covered it.

## Decision

Logic is written in Go embedded functions (`crossplane function generate --language go`), using the generated bindings in `schemas/`, with unit tests
that state behaviour by name. **One function per domain**, shared by the kinds of that domain: `fn-persona` (`XPersona`), `fn-policy`
(`XPolicy`), `fn-scm` (`XScmConnection`), `fn-dex` (the four `XDex*` kinds). OpenTofu is used only to read vendor APIs. Compositions stay a
single pipeline step. The functions ship inside PerAuth's package only.

Names start with `fn-`: the CLI publishes a function as `<repository>_<name>` and Crossplane installs it under a DNS label of that path, which drops the
`_` — so `perauth` and the name always run together. `fn-persona` reads as `wxops-idp-perauthfn-persona`; `persona` alone would read `…perauthpersona`.

## Consequences

Typed inputs, a debugger, unit tests. Four images instead of seven, and a mistake in one domain does not stop the others; each function measured about 9 MB
of memory on a running control plane. Code shared across domains goes in a small module wired like `schemas/`, once a third function needs it.
