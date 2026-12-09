# ADRs

Lifecycle: Proposed → Accepted → (Superseded by ADR-NNN). Copy [`TEMPLATE.md`](TEMPLATE.md); number in order.

| ADR | Decision | Status |
|---|---|---|
| [001](001-project-shape.md) | One Crossplane Project in `wxops.cloud`, built with the `crossplane` CLI v2.5.0; the API is a hand-written `definition.yaml` | Accepted (amended) |
| [002](002-go-functions.md) | Logic in Go embedded functions, not KCL; one function per domain | Accepted (amended) |
| [003](003-persona-owns-membership-and-bindings.md) | `XPersona` holds its members and its bindings | Accepted |
| [004](004-policy-cel-vap-first.md) | `XPolicy` templates are CEL, rendered as ValidatingAdmissionPolicy (default) or Kyverno; `owner-stamp` and `sa-guard` are Kyverno-only | Accepted (amended) |
| [005](005-compose-rbac-directly.md) | `XPersona` composes RoleBindings directly, without provider-kubernetes | Accepted |
