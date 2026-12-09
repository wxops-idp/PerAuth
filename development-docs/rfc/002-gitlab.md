# RFC-002: GitLab as a source of teams

## Status

Draft — 2026-12-04 · after the first release

## Summary

Add `vendor: gitlab` to `XScmConnection` and `XDexConnector`, so a GitLab group's subgroups become login groups exactly as Gitea and GitHub teams do: read-only
discovery through OpenTofu, login through Dex's GitLab connector. GitLab.com and self-managed GitLab, one module for both.

## Design

**What changes.** One more vendor in the places that already switch on it, nothing else:

| Where | Change |
|---|---|
| `apis/xscmconnections/definition.yaml` | `vendor` enum gains `gitlab`; `baseURL` optional (GitLab.com) as for GitHub |
| `functions/fn-scm/hcl/gitlab.tf` | data sources only, provider `gitlabhq/gitlab`; the token needs `read_api`, nothing more |
| `functions/fn-dex/connector.go` | the `gitlab` connector config: `baseURL`, `groups` from the connection's `orgs`, `useLoginAsID: false` |
| docs | the `XScmConnection` and `XDexConnector` pages, a GitLab row in the getting-started token table |

**The one real decision: what a GitLab group is called.** Gitea and GitHub have flat teams under an org, and PerAuth's group is `<org>:<team>`. GitLab
groups nest, and Dex's GitLab connector sends a group's full path — `acme/platform/sre`. Three places read the group today: `XPersona.members.teams`, the
team part as the namespace owner (`wxops.cloud/owner`, a label value: no `/`), and `XPolicy.scmOrgs` (`<org>:` as the prefix). Options:

1. **The group is what Dex sends, verbatim** (recommended). Discovery reports `acme/platform/sre` in `status.orgs[].teams[].group`, personas name it,
   every Dex client (Kubernetes, OpenBao, Grafana) sees the same string. PerAuth learns one rule per vendor: the org is the first path segment, the team
   is the rest, and the owner label is the team with `/` → `.` (`platform.sre`). `scmOrgs` matches `acme:` or `acme/`.
2. **Rewrite to `<org>:<team>` in Pinniped** (a FederationDomain identity transformation in CEL). Kubernetes sees `acme:platform.sre`, but OpenBao and
   every other Dex client still see `acme/platform/sre` — two names for one team.
3. **Only direct subgroups count** (`acme/platform`), deeper ones ignored. Simple, but nested groups are why people use GitLab.

Option 1 keeps "a group is what the login sends" true for every vendor, and the difference is contained in two small functions (split a group into org and
team; team to owner label), each with unit tests across all three vendors.

**Out of scope:** writing to GitLab (PerAuth never writes to an SCM), GitLab roles inside a group (`getGroupsPermission` stays off), Bitbucket and Azure
DevOps — each later vendor follows this RFC's shape.

## Rollout

- [ ] Spike: Dex's GitLab connector against gitlab.com — the exact `groups` claim for nested subgroups, and whether its `groups` filter takes a top group
      and admits its subgroups or needs every path listed.
- [ ] Spike: which `gitlabhq/gitlab` data source lists descendant groups (not only direct children), with `teamPrefix` and `maxTeams` applied as today.
- [ ] Group naming (option 1, or the choice made here) in `XPersona`, `XPolicy` and the owner label; unit tests for the three vendors side by side.
- [ ] `fn-scm` GitLab module and `fn-dex` connector; unit tests as for GitHub.
- [ ] Checked by hand against GitLab by the maintainer, as a guide step; no GitLab in the CI e2e suite.
- [ ] Docs: reference pages regenerated (`make reference`), the getting-started token table.

## Open questions

1. Group naming — option 1, 2 or 3 above.
2. Does GitHub get the same nested treatment later (GitHub has nested teams too, sent flat by Dex today)?
