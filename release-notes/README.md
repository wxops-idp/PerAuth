# Release notes

What a reader of a release should know beyond its commit list: the highlights, the breaking changes, and how to upgrade. One file per release,
`release-notes/vX.Y.Z.md`, copied from [`TEMPLATE.md`](TEMPLATE.md).

- **Optional**, except for a release with a breaking change (a `!` commit, such as `feat(api)!: …`): `make release` refuses it until the file exists.
- **No need to commit it first**: `make release` commits it, with `CHANGELOG.md`, `docs/` and `development-docs/`. `make release-notes VERSION=vX.Y.Z`
  previews the whole release text.
- The Release workflow puts it at the top of the GitHub release, above the changelog git-cliff writes from the commits.
