# ADR-005: `XPersona` composes RoleBindings directly, without provider-kubernetes

## Status

Accepted — 2026-12-03

## Context

Core wrapped every binding in a provider-kubernetes `Object`, with the provider holding `bind` on the persona and platform roles. Crossplane v2 composes any
Kubernetes resource itself.

## Decision

`XPersona`'s function emits `RoleBinding`s and `ClusterRoleBinding`s as composed resources. Crossplane's own service account gets one ClusterRole in
`deploy/`, aggregated with `rbac.crossplane.io/aggregate-to-crossplane`: write bindings, and `bind` only on the roles PerAuth defines — no `escalate`, no
writes to roles, never `cluster-admin`.

## Consequences

No provider and no ProviderConfig for Phase 1. Adding a bindable role is a reviewed change to that ClusterRole.
