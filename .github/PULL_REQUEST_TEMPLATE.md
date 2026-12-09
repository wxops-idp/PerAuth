<!-- The title is a Conventional Commit — `feat(persona): …`, `fix(policy): …`, `docs: …` — with `!` for a breaking change. It becomes the changelog line. -->

## What and why

<!-- One or two sentences. Link the issue: Closes #123. -->

## Checklist

- [ ] `make test` passes; behaviour is stated as a test name; `make e2e` too if behaviour on a cluster changed
- [ ] An API change: `make build` (with `schemas/` committed) and `make reference`; every new field has a description
- [ ] The docs say it: the kind's reference page, or the guide it changes
- [ ] A decision worth keeping is an ADR in `development-docs/adr/`
- [ ] A breaking change: `!` in the title, and `release-notes/<next version>.md` says how to upgrade
