# ADR-003: `XPersona` holds its members and its bindings

## Status

Accepted — 2026-12-03

## Context

In Core a team joined a persona through a label on its `XScmTeam`, and a separate `XPersonaBinding` granted roles. PerAuth has no team objects (the SCM
connection is read-only and only discovers teams).

## Decision

`XPersona` declares its members (`teams`, `groups`, `users`, `serviceAccounts`, and the owner mapping of [Core's ADR-006](https://github.com/wxops-idp/wxops-core/blob/main/development-docs/adr/006-team-owner-mapping.md)) and its `bindings` (role, scope,
namespaces). It is the only kind that emits RBAC — RoleBindings and ClusterRoleBindings, never Roles.

## Consequences

One object answers who is in a persona and what they get. Two kinds of Core become one; the RBAC rule is checked by unit tests.
