#!/usr/bin/env python3
"""Turn this template into the docs site of one project (or into the docs hub).

Fills the settings block of _config.yml, the brand colours, and generates the logo, favicons (favicon.ico and a 32px PNG), Apple touch icon and
1200x630 social card, from your images or from the project initials. Safe to run again with new values.

Examples:
  # a project served at https://docs.example.com/milkydns/
  python3 scripts/bootstrap.py --name MilkyDNS --tagline "DNS for small platforms" \\
      --url https://docs.example.com --baseurl /milkydns --repo https://github.com/your-org/milkydns \\
      --hub-url https://docs.example.com/ --icon ~/Pictures/milkydns.png --primary "#0f4c81" --accent "#ffb703"

  # the docs hub itself (the <org>.github.io repository, served at https://docs.example.com/)
  python3 scripts/bootstrap.py --mode hub --name "Example Docs" --url https://docs.example.com \\
      --repo https://github.com/your-org/your-org.github.io

Images need Pillow (pip install pillow); without it, the settings are still updated and images are skipped.
"""
import argparse
import os
import re
import shutil
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CONFIG = os.path.join(ROOT, "_config.yml")
COLORS = os.path.join(ROOT, "_sass", "brand_colors.scss")
IMAGES = os.path.join(ROOT, "assets", "images")
HEX = re.compile(r"^#[0-9a-fA-F]{6}$")
FONT_CANDIDATES = [
    "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
    "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
    "/Library/Fonts/Arial Bold.ttf",
    "/System/Library/Fonts/Supplemental/Arial Bold.ttf",
    "C:/Windows/Fonts/arialbd.ttf",
]


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def write(path, text):
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def quote(value):
    return '"' + value.replace("\\", "\\\\").replace('"', '\\"') + '"'


def set_key(text, key, value, indent=""):
    """Replace `<indent><key>: ...` (and a folded block below it) with a single quoted value."""
    pattern = re.compile(rf"^{indent}{re.escape(key)}:[^\n]*\n(?:{indent}  [^\n]*\n)*", re.M)
    if not pattern.search(text):
        sys.exit(f"bootstrap: '{indent}{key}:' not found in _config.yml")
    return pattern.sub(lambda _: f"{indent}{key}: {quote(value)}\n", text, count=1)


def set_list_item(text, parent, value, indent="  "):
    """Replace the single list item under `<indent><parent>:` (aux_links entries, social.links)."""
    pattern = re.compile(rf"^({indent}{re.escape(parent)}:\n{indent}  - )[^\n]*$", re.M)
    if not pattern.search(text):
        sys.exit(f"bootstrap: list '{parent}' not found in _config.yml")
    return pattern.sub(lambda m: m.group(1) + value, text, count=1)


def update_config(args):
    text = read(CONFIG)
    for key, value in (("title", args.name), ("tagline", args.tagline), ("description", args.description),
                       ("url", args.url), ("baseurl", args.baseurl), ("repo_url", args.repo),
                       ("hub_url", args.hub_url), ("gh_edit_repository", args.repo)):
        text = set_key(text, key, value)
    text = set_key(text, "latest_url", args.url + args.baseurl + "/", indent="  ")
    text = set_key(text, "name", args.name, indent="  ")  # social.name
    text = set_list_item(text, "GitHub", args.repo)
    text = set_list_item(text, "links", args.repo)
    has_hub_link = re.search(r"^  All docs:\n    - [^\n]*\n", text, re.M)
    if args.hub_url and has_hub_link:
        text = set_list_item(text, "All docs", args.hub_url)
    elif args.hub_url:
        text = text.replace("aux_links_new_tab:", f"  All docs:\n    - {args.hub_url}\naux_links_new_tab:", 1)
    elif has_hub_link:
        text = text.replace(has_hub_link.group(0), "", 1)
    write(CONFIG, text)


def update_colors(args):
    text = read(COLORS)
    for name, value in (("primary", args.primary), ("accent", args.accent), ("link", args.link)):
        if value is None:
            continue
        if not HEX.match(value):
            sys.exit(f"bootstrap: --{name} must be a hex colour like #1e3a6e, got {value!r}")
        text, n = re.subn(rf"^(\$brand-{name}:\s*)#[0-9a-fA-F]{{6}}", rf"\g<1>{value}", text, flags=re.M)
        if n != 1:
            sys.exit(f"bootstrap: $brand-{name} not found in _sass/brand_colors.scss")
    write(COLORS, text)


def brand_colors():
    text = read(COLORS)
    return {k: re.search(rf"^\$brand-{k}:\s*(#[0-9a-fA-F]{{6}})", text, re.M).group(1) for k in ("primary", "accent")}


def font(size):
    from PIL import ImageFont
    for path in FONT_CANDIDATES:
        if os.path.exists(path):
            return ImageFont.truetype(path, size)
    try:
        return ImageFont.load_default(size=size)  # Pillow >= 10.1
    except TypeError:
        return ImageFont.load_default()


def initials(name):
    words = re.findall(r"[A-Za-z0-9]+", name)
    if len(words) == 1 and re.search(r"[a-z][A-Z]", words[0]):  # CamelCase: MilkyDNS -> MD
        words = re.findall(r"[A-Z][a-z0-9]*", words[0])
    return "".join(w[0] for w in words[:2]).upper() or "D"


def hex_rgb(value):
    return tuple(int(value[i:i + 2], 16) for i in (1, 3, 5))


def make_icon(args, colors):
    """Square master icon (512px): the user's image, its transparent margin trimmed and centred on a square (so the mark fills a 16px
    favicon), or initials on a brand-coloured circle."""
    from PIL import Image, ImageDraw
    if args.icon:
        im = Image.open(os.path.expanduser(args.icon)).convert("RGBA")
        im = im.crop(im.getbbox() or (0, 0, im.width, im.height))
        side = max(im.size)
        square = Image.new("RGBA", (side, side), (0, 0, 0, 0))
        square.paste(im, ((side - im.width) // 2, (side - im.height) // 2))
        return square.resize((512, 512), Image.LANCZOS)
    im = Image.new("RGBA", (512, 512), (0, 0, 0, 0))
    draw = ImageDraw.Draw(im)
    draw.ellipse((8, 8, 504, 504), fill=hex_rgb(colors["primary"]))
    text = initials(args.name)
    f = font(220 if len(text) == 1 else 190)
    draw.text((256, 262), text, font=f, fill=hex_rgb(colors["accent"]), anchor="mm")
    return im


def make_social(args, colors, icon):
    """1200x630 card: the user's image center-cropped, or icon + name + tagline on the brand colour."""
    from PIL import Image, ImageDraw
    if args.social:
        im = Image.open(os.path.expanduser(args.social)).convert("RGB")
        target = 1200 / 630
        if im.width / im.height > target:
            w = round(im.height * target)
            im = im.crop(((im.width - w) // 2, 0, (im.width - w) // 2 + w, im.height))
        else:
            h = round(im.width / target)
            im = im.crop((0, (im.height - h) // 2, im.width, (im.height - h) // 2 + h))
        return im.resize((1200, 630), Image.LANCZOS)
    base = hex_rgb(colors["primary"])
    im = Image.new("RGB", (1200, 630), base)
    draw = ImageDraw.Draw(im)
    for y in range(630):  # vertical gradient to a darker shade
        k = 1 - 0.35 * y / 630
        draw.line([(0, y), (1200, y)], fill=tuple(int(c * k) for c in base))
    draw.ellipse((80, 155, 400, 475), fill=(255, 255, 255))  # light ring so the icon stands out
    small = icon.resize((300, 300), Image.LANCZOS)
    im.paste(small, (90, 165), small)

    max_w = 1200 - 450 - 60
    size = 78
    while size > 40 and draw.textlength(args.name, font=font(size)) > max_w:  # shrink long names
        size -= 4
    lines, line = [], ""
    for word in args.tagline.split():  # wrap the tagline on up to two lines
        trial = (line + " " + word).strip()
        if line and draw.textlength(trial, font=font(34)) > max_w:
            lines.append(line)
            line = word
        else:
            line = trial
    lines.append(line)
    if len(lines) > 2:
        lines = lines[:2]
        lines[1] = lines[1].rstrip(".,;") + "…"

    y = 250
    draw.text((450, y), args.name, font=font(size), fill=(255, 255, 255), anchor="ls")
    for text in lines:
        y += 62 if text is lines[0] else 44
        draw.text((452, y), text, font=font(34), fill=hex_rgb(colors["accent"]), anchor="ls")
    draw.text((452, y + 64), (args.url + args.baseurl).replace("https://", ""), font=font(26),
              fill=(220, 225, 235), anchor="ls")
    return im


def update_images(args):
    try:
        from PIL import Image  # noqa: F401
    except ImportError:
        print("bootstrap: Pillow is not installed (pip install pillow): images were not generated")
        return []
    from PIL import Image
    colors = brand_colors()
    icon = make_icon(args, colors)
    os.makedirs(IMAGES, exist_ok=True)
    out = []
    for name, size in (("logo.png", 256), ("apple-touch-icon.png", 180), ("favicon-32.png", 32)):
        path = os.path.join(IMAGES, name)
        icon.resize((size, size), Image.LANCZOS).save(path, optimize=True)
        out.append(path)
    path = os.path.join(ROOT, "favicon.ico")  # at the site root, where browsers look first; Just the Docs links it
    icon.save(path, sizes=[(16, 16), (32, 32), (48, 48), (64, 64)])
    out.append(path)
    path = os.path.join(IMAGES, "social-card.jpg")
    make_social(args, colors, icon).save(path, "JPEG", quality=85, optimize=True, progressive=True)
    out.append(path)
    return out


def apply_mode(args):
    """hub: the hub page becomes the home page and the project skeleton goes; project: hub files go."""
    hub = os.path.join(ROOT, "hub")
    removed = []
    if args.mode == "hub":
        if os.path.isdir(hub):
            shutil.copyfile(os.path.join(hub, "index.md"), os.path.join(ROOT, "index.md"))
            if os.path.isdir(os.path.join(hub, "redirects")):
                shutil.copytree(os.path.join(hub, "redirects"), os.path.join(ROOT, "redirects"), dirs_exist_ok=True)
            shutil.rmtree(hub)
            removed.append("hub/ (moved to index.md and redirects/)")
        if os.path.isdir(os.path.join(ROOT, "docs")):
            shutil.rmtree(os.path.join(ROOT, "docs"))
            removed.append("docs/ (the hub has no guides of its own)")
        page404 = os.path.join(ROOT, "404.md")
        write(page404, read(page404).replace("[Getting started]({{ site.baseurl }}{% link docs/getting-started.md %})",
                                              "[the list of projects]({{ '/' | relative_url }})"))
    else:
        for path in (hub, os.path.join(ROOT, "_data", "projects.yml")):
            if os.path.isdir(path):
                shutil.rmtree(path)
                removed.append(os.path.relpath(path, ROOT) + "/")
            elif os.path.exists(path):
                os.remove(path)
                removed.append(os.path.relpath(path, ROOT))
    return removed


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--name", required=True, help="project name (site title)")
    p.add_argument("--tagline", default="", help="one line under the title")
    p.add_argument("--description", default="", help="one or two sentences for search engines and link previews")
    p.add_argument("--url", required=True, help="site origin, e.g. https://docs.example.com (no trailing slash)")
    p.add_argument("--baseurl", default=None, help='path under the origin, e.g. /milkydns ("" for its own domain)')
    p.add_argument("--repo", required=True, help="repository URL")
    p.add_argument("--hub-url", default="", help='docs hub URL for the "All docs" header link (empty: no link)')
    p.add_argument("--primary", help="primary brand colour, e.g. #1e3a6e")
    p.add_argument("--accent", help="accent brand colour, e.g. #f4c430")
    p.add_argument("--link", help="link colour, e.g. #326ce5")
    p.add_argument("--icon", help="square-ish logo image (PNG/JPG, 512px or more); default: initials")
    p.add_argument("--social", help="wide image for link previews, cropped to 1200x630; default: generated card")
    p.add_argument("--mode", choices=("project", "hub"), default="project",
                   help="project: one project's docs (default); hub: the docs hub listing every project")
    args = p.parse_args()

    args.url = args.url.rstrip("/")
    if args.mode == "hub":
        args.baseurl = ""
        args.hub_url = ""
    elif args.baseurl is None:
        args.baseurl = "/" + re.sub(r"[^a-z0-9-]+", "-", args.name.lower()).strip("-")
    if args.baseurl and not args.baseurl.startswith("/"):
        args.baseurl = "/" + args.baseurl
    args.baseurl = args.baseurl.rstrip("/")
    args.tagline = args.tagline or f"Documentation for {args.name}"
    args.description = args.description or f"{args.name}: {args.tagline}."

    update_config(args)
    update_colors(args)
    images = update_images(args)
    removed = apply_mode(args)

    print(f"Bootstrapped '{args.name}' ({args.mode}) -> {args.url}{args.baseurl}/")
    print("  updated: _config.yml, _sass/brand_colors.scss")
    for path in images:
        print("  image:  ", os.path.relpath(path, ROOT))
    for path in removed:
        print("  removed:", path)
    print("Next: edit index.md and docs/, preview with `bundle exec jekyll serve`, then push (see README.md).")


if __name__ == "__main__":
    main()
