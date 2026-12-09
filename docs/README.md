# wxops-docs-template

A ready-to-brand documentation site for any project, built on [Just the Docs](https://just-the-docs.com) and
plain Markdown. Copy it, run one command to set the name, URLs, colours and images, write your pages, push.
GitHub Pages builds it with no extra tooling.

The same template also builds the **docs hub**: one landing page at `docs.example.com` that lists every project,
while each project publishes its own docs at `docs.example.com/<project>/`.

**What you get**

- Plain Markdown that reads the same on GitHub and on the site: GitHub alerts (`> [!NOTE]`), Mermaid diagrams,
  relative links
- Sidebar, search, breadcrumbs, per-page table of contents, "Edit this page on GitHub"
- Light and dark mode: follows the system setting, remembered switch in the header, no flash between pages,
  smooth fade, diagrams redrawn in the matching colours
- Brand in one place: three colours, a logo, a social card
- SEO: per-page descriptions, canonical URLs, Open Graph / Twitter cards, JSON-LD, `sitemap.xml`, `robots.txt`
- Larger reading text and a wider reading column than the theme default
- Archived-version mode: banner on every page and `noindex`, for the docs of an old major version
- Docs hub mode: project cards from one YAML file, short links to sites on other domains

---

## Contents

- [Start a new project's docs](#start-a-new-projects-docs)
- [Bootstrap options](#bootstrap-options)
- [What to edit](#what-to-edit)
- [Write the docs](#write-the-docs)
- [Serve many projects under one docs domain](#serve-many-projects-under-one-docs-domain)
- [Archive an old major version](#archive-an-old-major-version)
- [Docs inside a code repository](#docs-inside-a-code-repository)
- [Colours, dark mode and layout](#colours-dark-mode-and-layout)
- [SEO checklist](#seo-checklist)
- [Preview locally](#preview-locally)
- [Update the theme](#update-the-theme)

---

## Start a new project's docs

1. **Copy the template.** On GitHub, mark this repository as a template (Settings → General → Template repository)
   and use **Use this template**, or copy the files into a new repository.
2. **Bootstrap it** with the project's name, URLs and images (Python 3; images need `pip install pillow`):

   ```bash
   python3 scripts/bootstrap.py \
     --name "MilkyDNS" --tagline "Simple DNS for small platforms" \
     --url https://docs.example.com --baseurl /milkydns \
     --repo https://github.com/your-org/milkydns --hub-url https://docs.example.com/ \
     --primary "#0f4c81" --accent "#ffb703" \
     --icon path/to/logo.png --social path/to/banner.jpg
   ```

   It fills the settings block of `_config.yml` and `_sass/brand_colors.scss`, generates `logo.png`,
   `favicon-32.png`, `apple-touch-icon.png` and the 1200×630 `social-card.jpg` in `assets/images/`, plus `favicon.ico` at the
   site root, and removes the hub-only files. Without `--icon` / `--social` it draws an initials logo and a card in your colours. Run it
   again any time to change the values.
3. **Write the content**: `index.md` (home page) and the pages under `docs/`. Start with
   `docs/guides/writing-docs.md`, which shows every feature, then replace the placeholder pages.
4. **Preview**: `bundle install && bundle exec jekyll serve`, then open `http://127.0.0.1:4000/<baseurl>/`
   (for example `http://127.0.0.1:4000/milkydns/`).
5. **Publish**: push to `main`, and in the repository settings set **Pages → Source: GitHub Actions**. The
   workflow `.github/workflows/pages.yml` builds and deploys the site.

## Bootstrap options

| Option | Required | What it sets |
|--------|----------|--------------|
| `--name` | yes | Site title, social name, initials logo |
| `--url` | yes | Site origin, e.g. `https://docs.example.com` |
| `--repo` | yes | Repository link in the header, "Edit this page" links |
| `--baseurl` | no | Path under the origin, e.g. `/milkydns`; `""` when the site has its own domain. Default: the name in kebab case |
| `--tagline` | no | Line under the title on the home page and on the social card |
| `--description` | no | Site description for search results and link previews |
| `--hub-url` | no | "All docs" link back to the docs hub; empty hides it |
| `--primary`, `--accent`, `--link` | no | Brand colours (hex) |
| `--icon` | no | Logo image (square-ish, 512px or more); cropped to a square |
| `--social` | no | Wide image for link previews; cropped to 1200×630 |
| `--mode hub` | no | Turn the copy into the docs hub (see below) |

## What to edit

| You want to change | Edit |
|--------------------|------|
| Name, tagline, description, URLs, hub link, archived mode | Settings block at the top of `_config.yml` |
| Brand colours | `_sass/brand_colors.scss` (both light and dark palettes derive from it) |
| Fine-tune light / dark palettes | `_sass/color_schemes/brand.scss`, `brand-dark.scss` |
| Logo, favicon, social card | `assets/images/` and `favicon.ico` (or re-run `bootstrap.py`) |
| Home page | `index.md` |
| Pages and sidebar | `docs/` (front matter `title`, `parent`, `nav_order`) |
| Layout widths | `_sass/custom/setup.scss` |
| Component styles (hero, cards, steps, banner, switch) | `_sass/custom/custom.scss` |
| Head tags, dark-mode script, favicon links | `_includes/head_custom.html` |
| Header switch and archived banner | `_includes/header_custom.html` |

## Write the docs

Every page is a Markdown file with a short front matter block:

```yaml
---
title: My guide        # sidebar name and browser tab title
parent: Guides         # section it belongs to (omit for a top-level page)
nav_order: 2           # position in the sidebar
description: "One sentence for search results and link previews."
---
```

Rules that keep pages readable on both GitHub and the site (the full list, with examples, is in
`docs/guides/writing-docs.md`):

- Use GitHub alerts for callouts (`> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`, `> [!WARNING]`, `> [!CAUTION]`).
- Use ` ```mermaid ` code blocks for diagrams.
- Link pages with relative links to `.md` files; in HTML blocks use
  `{{ site.baseurl }}{% link docs/page.md %}` (Jekyll 3 does not add the base URL by itself).
- Put each code comment on its own line; long trailing comments get cut off.
- Do not write literal `{{ }}` (Helm / Go templates) in pages: Jekyll runs Liquid on every page. Wrap such
  examples in a Liquid `raw` block, or link to the file on GitHub.

## Serve many projects under one docs domain

```mermaid
flowchart TB
    dns["DNS: docs.example.com CNAME your-org.github.io"] --> hub
    hub["your-org.github.io repository<br/>(bootstrap --mode hub)<br/>docs.example.com/"]
    hub -->|"/milkydns/"| p1["milkydns repository<br/>baseurl: /milkydns"]
    hub -->|"/wxops-core/"| p2["wxops-core repository<br/>baseurl: /wxops-core"]
    hub -->|"/milkydns-v1/"| p3["milkydns-v1 repository (archived)<br/>baseurl: /milkydns-v1"]
    hub -.->|"/other-project/ redirect"| ext["Project in another GitHub org<br/>its own domain"]
```

GitHub Pages serves an organisation's site from the repository named `<org>.github.io`. Once that site has a
custom domain, **every other repository of the same organisation that publishes Pages without its own custom
domain is served under that domain at `/<repository-name>/`**. So the hub and each project stay separate
repositories (separate builds, releases and search) but share one domain, with no redirects.

**1. DNS.** Add a `CNAME` record `docs.example.com` → `your-org.github.io`.

**2. The hub** (repository `your-org.github.io`):

```bash
python3 scripts/bootstrap.py --mode hub --name "Example Docs" \
  --tagline "Documentation for every Example project" \
  --url https://docs.example.com --repo https://github.com/your-org/your-org.github.io
```

Hub mode makes `hub/index.md` the home page, keeps the redirect pages, removes the `docs/` skeleton and sets
`baseurl: ""`. Then:

- List the projects in `_data/projects.yml` (name, one-line description, docs path, repository, status, version,
  archived versions). The home page renders them as cards with `{% include project_cards.html %}`.
- Settings → Pages: Source **GitHub Actions**, Custom domain **docs.example.com**, **Enforce HTTPS**. With an
  Actions deployment the domain is set here, not with a `CNAME` file.

**3. Each project** (repository `milkydns`, `wxops-core`, ...): bootstrap it with `--url https://docs.example.com`,
`--baseurl /<repository-name>` and `--hub-url https://docs.example.com/`, enable Pages with GitHub Actions, and
**leave its custom domain empty**. It appears at `docs.example.com/<repository-name>/`.

**4. Projects outside the organisation** (another GitHub org, or their own domain) cannot be served under the hub
domain. Give them a short link instead: copy `redirects/other-project.md`, set `permalink` and `redirect_to`, and
point the card's `docs` at the short link.

**Rules**

| Rule | Why |
|------|-----|
| `baseurl` = `/<repository-name>`, exactly | GitHub serves the project at its repository name; a rename changes the URL |
| No custom domain on project repositories | Otherwise they move off the hub domain |
| Hub pages and redirects never use a project's repository name as their path | The project's own site would be hidden |
| Use lowercase, short repository names | They become the URL |
| One organisation per docs domain | Only repositories of the hub's organisation are served under its domain |

Each site keeps its own search. Readers move between sites with the **All docs** header link and the hub cards,
and the light / dark choice is shared by every site on the domain.

## Archive an old major version

Latest-only docs are simpler than versioned docs. When a new major version replaces the old one, freeze the old
docs as their own site:

1. Create a repository named after the version (for example `milkydns-v1`) from the last docs of that version.
2. In its `_config.yml`: `baseurl: /milkydns-v1`, and turn on archived mode:

   ```yaml
   archived:
     enabled: true
     version: v1
     latest_url: https://docs.example.com/milkydns/
   ```

   Every page then shows "You are reading the archived v1 docs ... Go to the latest docs" and carries
   `<meta name="robots" content="noindex">`, so search engines send readers to the latest docs.
3. Publish it once, then archive the repository on GitHub so it stays read-only. Check once that the site is
   still published after archiving.
4. Add it to the project's card in the hub's `_data/projects.yml`:

   ```yaml
   archived_versions:
     - name: v1
       url: /milkydns-v1/
   ```

If readers need docs for several releases side by side, or old versions get regular doc fixes, a versioned
docs tool fits better than archives.

## Docs inside a code repository

The site does not need its own repository. Copy the template into a folder of the code repository, for example
`website/`, then:

- In `.github/workflows/pages.yml`, set `SITE_DIR: website` and change the `paths` filter to `website/**`.
- In `_config.yml`, set `gh_edit_source: website` so "Edit this page" points at the right files.
- Move the workflow to the repository's `.github/workflows/` folder.

## Colours, dark mode and layout

- **Colours**: `_sass/brand_colors.scss` holds `$brand-primary`, `$brand-accent` and `$brand-link`. The light
  palette uses the primary colour for headings and buttons; the dark palette uses the accent colour for headings
  and lightens the link and button colours for contrast.
- **Dark mode**: the theme's light stylesheet always loads; the dark stylesheet is a second layer added while the
  page loads, so the first paint already has the right colours. The switch flips that layer on or off. The
  choice is stored under the `docs-theme` key, shared by every docs site on the same domain.
- **Layout**: `_sass/custom/setup.scss` sets the sidebar width (15rem) and the reading column (64rem); the reading
  size (18px body text, larger code and tables) is at the top of `_sass/custom/custom.scss`.

## SEO checklist

- [ ] A one-sentence `description:` on every page (unique per page)
- [ ] A real `social-card.jpg` (1200×630) with the project's name
- [ ] Specific page headings ("Create a K3s cluster", not "K3s")
- [ ] After the first deploy: verify the domain in Google Search Console and submit `<site>/sitemap.xml`
- [ ] Repository website field set to the docs URL, and topics added
- [ ] Old versions archived with `noindex` (see above)

## Preview locally

```bash
bundle install
bundle exec jekyll serve      # http://127.0.0.1:4000/<baseurl>/
```

The `Gemfile` uses the `github-pages` gem, so the preview builds with the same Jekyll version and plugins as
GitHub Pages. A page that links to a missing page fails the build with a `Could not find document` error.

## Update the theme

The theme version is pinned in `_config.yml` (`remote_theme: just-the-docs/just-the-docs@v0.10.1`). To update,
change the tag, preview locally, and check the light / dark switch and a page with a Mermaid diagram. This template
overrides only the documented hooks (`_includes/head_custom.html`, `header_custom.html`, `mermaid_config.js`,
`_sass/custom/`, `_sass/color_schemes/`), so theme updates rarely need changes here.
