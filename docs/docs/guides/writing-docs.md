---
title: Writing docs
parent: Guides
nav_exclude: true   # for contributors; not part of the published guides
description: "How to write pages for this docs site in plain Markdown that renders the same on GitHub and on the site."
nav_order: 1
---

# Writing docs
{: .no_toc }

Every page is plain Markdown: it reads the same on github.com and on this site. This page shows each
feature in use; delete it, or keep it as the project's writing guide.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## A new page

Create a `.md` file under `docs/` with a short front matter block. The sidebar is built from it:

```yaml
---
title: My guide            # sidebar name and browser tab title
parent: Guides             # the section it belongs to (omit for a top-level page)
nav_order: 2               # position in the sidebar
description: "One sentence for search results and link previews."
---
```

## Callouts

GitHub alert syntax, rendered on both GitHub and the site:

> [!NOTE]
>
> Useful information the reader should notice.

> [!TIP]
>
> A better or faster way to do something.

> [!WARNING]
>
> Something that can break or lose data.

## Diagrams

Mermaid code blocks become diagrams (and follow light / dark mode):

```mermaid
flowchart LR
    user["Reader"] --> site["Docs site"]
    site --> guide["Guide"]
    site --> ref["Reference"]
```

## Code and tables

```bash
# Put each comment on its own line: long trailing comments get cut off in narrow code blocks
project-name deploy --env staging
```

| Option | Default | Description |
|--------|---------|-------------|
| `--env` | `dev` | Target environment |

## Links

- Between pages, use relative links to the `.md` file: [Getting started](../getting-started.md).
  They work on GitHub, and Jekyll turns them into page links on the site.
- On the home page and in HTML blocks, use `{% raw %}{{ site.baseurl }}{% link docs/getting-started.md %}{% endraw %}`:
  the build fails if the page does not exist, and `site.baseurl` keeps the link working when the site
  is served under a path such as `docs.example.com/<project>/` (Jekyll 3 does not add it on its own).

## Rules that keep Markdown portable

| Do | Why |
|----|-----|
| GitHub alerts (`> [!NOTE]`) | Native on GitHub, rendered by `assets/js/callouts.js` on the site |
| ` ```mermaid ` blocks | Native on GitHub, rendered by the theme on the site |
| Relative links to `.md` files | Work on GitHub; Jekyll rewrites them |
| Page settings in front matter of pages under `docs/`, or in `_config.yml` `defaults:` for READMEs | GitHub shows front matter in READMEs as a table |
| No literal `{% raw %}{{ }}{% endraw %}` in pages (Helm / Go templates) | Jekyll runs Liquid on every page: wrap such examples in a Liquid `raw` / `endraw` block, or link to the file on GitHub |
| Relative image paths | Work in both places |
