#!/usr/bin/env python3
"""The demo's script: each chapter's commands and what the diagram (flow.d2) does when each command answers.
Usage: story.py tapes | frames | scene <n> | join — build.sh runs them in that order."""
import base64
import hashlib
import math
import pathlib
import re
import shutil
import subprocess
import sys

from PIL import Image, ImageChops, ImageDraw

HERE = pathlib.Path(__file__).resolve().parent
OUT = HERE / "out"
WIDTH, DIAGRAM_H, FPS = 1400, 370, 24
SCALE = 1360 / 4910   # the widest frame (raw D2 pixels) fits WIDTH: one scale for all, so boxes never move
HOP = 0.45           # seconds a request spends on each arrow
APPEAR = 0.8         # seconds new boxes take to fade in, before the command's answer shows
GIF_SPEED = 1.4      # the GIF plays faster than the video (out/perauth-demo.mp4 stays real time)
FADE = 0.6           # seconds each chapter takes to turn into the next
TITLE_H = 52         # the diagram's title band, which dips to white between chapters
TERMINAL_TEXT, TERMINAL_BG = (22, 418, 1377, 727), (23, 23, 23)   # where the terminal's text is, in a scene frame, and its background
PACKET = "#1a73e8"   # the dot that travels an arrow: a request, or PerAuth writing to Dex and Gitea

# The diagram's arrows, as flow.d2 declares them.
EDGES = {
    "login": "who -> k8s.traefik", "tp": "k8s.traefik -> k8s.pinniped", "pd": "k8s.pinniped -> k8s.dex", "dg": "k8s.dex -> git",
    "pr": "k8s.pinniped -> k8s.api.rbac", "rg": "k8s.api.rbac -> k8s.api.guard", "gres": "k8s.api.guard -> result",
    "xg": "k8s.xp -> git", "xd": "k8s.xp -> k8s.dex", "xr": "k8s.xp -> k8s.api.rbac", "xgu": "k8s.xp -> k8s.api.guard",
}
NODES = ["who", "git", "k8s", "k8s.traefik", "k8s.pinniped", "k8s.dex", "k8s.xp", "k8s.api", "k8s.api.rbac", "k8s.api.guard", "result"]
DEFAULT_LABELS = {"result": "decision", "k8s.api.guard": "Guardrails\nfrom XPolicy"}

BOB = "bob@example.com\nacme:payment"
ALICE = "alice@example.com\nacme:platform"
DONE = {"k8s.api.rbac": "ok", "k8s.api.guard": "ok", "result": "ok", "login": "ok", "tp": "ok", "pr": "ok", "rg": "ok", "gres": "ok"}

# A chapter: its title, whose shell, the diagram at its start, and its commands. Each command's beat says what changes when it answers:
# `set` (box or arrow → class), `labels`, and `hops`, the arrows a request travels before the answer.
CHAPTERS = [
    dict(title="1  make run: kind, Crossplane and PerAuth", user="admin", steps=[
        ("make run", dict(set={"k8s": "new", "k8s.xp": "new"})),
        ("kubectl wait --for=condition=Healthy functions --all", dict(set={"k8s": "idle", "k8s.xp": "ok"})),
    ]),
    dict(title="2  A LoadBalancer and Traefik", user="admin", steps=[
        ("make lb traefik", dict(set={"k8s.traefik": "new"})),
        ("export DOMAIN=$(make -s domain); echo $DOMAIN", dict(set={"k8s.traefik": "ok"})),
    ]),
    dict(title="3  Production mode: TLS, Dex and Pinniped", user="admin", steps=[
        ("make production", dict(set={"k8s.dex": "new", "k8s.pinniped": "new", "tp": "on", "pd": "on", "xd": "on"},
                                 labels={"k8s.traefik": "Traefik\nTLS"})),
        ("kubectl get jwtauthenticator", dict(set={"k8s.dex": "ok", "k8s.pinniped": "ok", "tp": "ok", "pd": "ok", "xd": "ok"})),
    ]),
    dict(title="4  Connect Gitea: its teams become groups", user="admin", steps=[
        ("envsubst < assets/demo/gitea.yaml | kubectl apply -f -", dict(set={"git": "new", "xg": "on", "dg": "on"})),
        ("kubectl wait --for=jsonpath={.status.ready}=true xscmconnection,xdexconnector --all --timeout=5m",
         dict(set={"xg": "ok", "dg": "ok", "k8s.xp": "ok", "k8s.dex": "ok"})),
        ("""kubectl get xscmconnection gitea -o jsonpath='{range .status.orgs[*].teams[*]}{.group}{"\\n"}{end}'""",
         dict(set={"git": "ok"})),
    ]),
    dict(title="5  Declare access: XPersona and XPolicy", user="admin", steps=[
        ("kubectl apply -f examples/walkthrough/06-access.yaml",
         dict(set={"k8s.api": "new", "k8s.api.rbac": "new", "k8s.api.guard": "new", "xr": "on", "xgu": "on", "pr": "idle", "rg": "idle"})),
        ("kubectl wait --for=jsonpath={.status.ready}=true xpersona,xpolicy --all --timeout=5m",
         dict(set={"k8s.api": "ok", "k8s.api.rbac": "ok", "k8s.api.guard": "ok", "xr": "ok", "xgu": "ok"})),
    ]),
    dict(title="6  Bob logs in: his Gitea team comes with him", user="bob", start=dict(set={"who": "new", "login": "idle"}, labels={"who": BOB}), steps=[
        ("kubectl auth whoami | head -3 | column -t",
         dict(hops=["login", "tp", "pd", "dg"], set={"who": "ok", "git": "ok", "login": "ok", "tp": "ok", "pd": "ok", "dg": "ok"})),
    ]),
    dict(title="7  Bob deploys in his team's namespace", user="bob", start=dict(set={"who": "new", "result": "idle", "gres": "idle"}), steps=[
        ("kubectl create deployment web -n payment-dev --image=nginx --dry-run=server",
         dict(hops=["login", "tp", "pr", "rg"], set=DONE, labels={"result": "ALLOWED"})),
    ]),
    dict(title="8  Bob tries kube-system", user="bob", start=dict(set={"who": "new"}), steps=[
        ("kubectl create deployment web -n kube-system --image=nginx --dry-run=server",
         dict(hops=["login", "tp", "pr"], set={"login": "ok", "tp": "ok", "pr": "no", "k8s.api.rbac": "no", "result": "no"},
              labels={"result": "REFUSED by RBAC"})),
    ]),
    dict(title="9  Bob deletes a protected Deployment", user="bob", start=dict(set={"who": "new"}), steps=[
        ("kubectl delete deployment ledger -n payment-dev --dry-run=server",
         dict(hops=["login", "tp", "pr", "rg"], set={"login": "ok", "tp": "ok", "pr": "ok", "k8s.api.rbac": "ok", "rg": "no",
                                                     "k8s.api.guard": "no", "gres": "no", "result": "no"},
              labels={"result": "REFUSED by a guardrail"})),
    ]),
    dict(title="10  Alice, platform team, is exempt", user="alice",
         start=dict(set={"who": "new"}, labels={"who": ALICE, "k8s.api.guard": "Guardrails\nplatform exempt"}), steps=[
        ("kubectl delete deployment ledger -n payment-dev --dry-run=server",
         dict(hops=["login", "tp", "pr", "rg"], set=DONE, labels={"result": "ALLOWED"})),
    ]),
]


# ---- the diagram's states ----------------------------------------------------------------------------------------------------------------

def initial():
    return dict(title="PerAuth", cls={n: "hide" for n in [*NODES, *EDGES]}, labels={})


def apply(state, changes=None, labels=None):
    s = dict(title=state["title"], cls=dict(state["cls"]), labels=dict(state["labels"]))
    s["cls"].update(changes or {})
    s["labels"].update(labels or {})
    return s


def settle(state, chapter):
    """A chapter starts with the last one's colours calmed to grey; what was hidden stays hidden."""
    cls = {k: ("idle" if v in ("new", "ok", "no", "on") else v) for k, v in state["cls"].items()}
    labels = {k: v for k, v in state["labels"].items() if k not in DEFAULT_LABELS}
    s = dict(title=chapter["title"], cls=cls, labels=labels)
    start = chapter.get("start", {})
    return apply(s, start.get("set"), start.get("labels"))


def d2_source(state):
    q = lambda text: '"' + text.replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n") + '"'
    lines = [(HERE / "flow.d2").read_text(), f"title.label: {q(state['title'])}"]
    for key, cls in state["cls"].items():
        if key in EDGES:
            lines.append(f"({EDGES[key]})[0].class: e-{cls}")
        else:
            lines.append(f"{key}.class: {cls}")
    for key, text in {**DEFAULT_LABELS, **state["labels"]}.items():
        lines.append(f"{key}.label: {q(text)}")
    return "\n".join(lines) + "\n"


def frame(state):
    """Render a state once (cached by its D2 source); returns the PNG fitted to the diagram's band."""
    src = d2_source(state)
    key = hashlib.sha1(src.encode()).hexdigest()[:12]
    png = OUT / "frames" / f"{key}.png"
    if not png.exists():
        png.parent.mkdir(parents=True, exist_ok=True)
        d2 = png.with_suffix(".d2")
        d2.write_text(src)
        subprocess.run(["d2", "--elk-nodeNodeBetweenLayers=30", "--elk-edgeNodeBetweenLayers=20", str(d2), str(png.with_suffix(".raw.png"))],
                       check=True, capture_output=True)
        im = Image.open(png.with_suffix(".raw.png")).convert("RGB")
        im = im.resize((round(im.width * SCALE), round(im.height * SCALE)), Image.LANCZOS)   # one scale for all: boxes never move
        canvas = Image.new("RGB", (WIDTH, DIAGRAM_H), "white")
        canvas.paste(im, (20, 8))
        canvas.save(png)
    return png


def arrows(state):
    """Each arrow's path in the frame's pixels, read from the SVG D2 renders for the same state (the same layout as its PNG)."""
    png = frame(state)
    svg = png.with_suffix(".svg")
    if not svg.exists():
        subprocess.run(["d2", "--elk-nodeNodeBetweenLayers=30", "--elk-edgeNodeBetweenLayers=20", str(png.with_suffix(".d2")), str(svg)],
                       check=True, capture_output=True)
    text = svg.read_text()
    vb = [float(v) for v in re.search(r'<svg class="[^"]*" width="[^"]*" height="[^"]*" viewBox="([^"]+)"', text).group(1).split()]
    raw_w = Image.open(png.with_suffix(".raw.png")).width
    k = raw_w / vb[2] * SCALE
    names = {}
    for key, edge in EDGES.items():
        a, b = edge.split(" -> ")
        prefix = ""
        while a.split(".")[0] == b.split(".")[0] and "." in a and "." in b:   # D2 names an arrow inside a container from there
            head = a.split(".")[0]
            prefix, a, b = prefix + head + ".", a[len(head) + 1:], b[len(head) + 1:]
        names[base64.b64encode(f"{prefix}({a} -&gt; {b})[0]".encode()).decode()] = key
    paths = {}
    for m in re.finditer(r'<g class="([A-Za-z0-9+/=]+) e-[a-z]+">', text):
        key = names.get(m.group(1))
        d = re.search(r'<path d="([^"]+)"', text[m.end():]).group(1)
        subs = re.findall(r"M[^M]+", d)[::2]                                     # the sketch draws every segment twice
        points = []
        for sub in subs:
            nums = [float(v) for v in re.findall(r"-?\d*\.?\d+(?:e-?\d+)?", sub)]
            points += [(nums[0], nums[1])] if not points else []
            points.append((nums[-2], nums[-1]))
        head = re.search(r'transform="translate\(([-\d.]+) ([-\d.]+)\)', text[m.end():])   # the arrowhead: where the arrow ends
        if head and math.dist(points[0], tuple(map(float, head.groups()))) < math.dist(points[-1], tuple(map(float, head.groups()))):
            points.reverse()
        if key:
            paths[key] = [((x - vb[0]) * k + 20, (y - vb[1]) * k + 8) for x, y in points]
    return paths


def along(points, f):
    """The point a fraction f of the way along a polyline."""
    lengths = [math.dist(a, b) for a, b in zip(points, points[1:])]
    goal = f * sum(lengths)
    for (a, b), n in zip(zip(points, points[1:]), lengths):
        if goal <= n and n:
            return a[0] + (b[0] - a[0]) * goal / n, a[1] + (b[1] - a[1]) * goal / n
        goal -= n
    return points[-1]


def draw_packets(img, packets, t):
    live = [(t0, t1, pts) for t0, t1, pts in packets if t0 <= t <= t1]
    if not live:
        return img
    img = img.copy()
    draw = ImageDraw.Draw(img)
    for t0, t1, pts in live:
        f = (t - t0) / (t1 - t0)
        for lag, r in ((0.12, 3), (0.06, 5), (0.0, 8)):                         # a short tail behind the dot
            x, y = along(pts, max(0.0, f - lag))
            draw.ellipse((x - r, y - r, x + r, y + r), fill=PACKET, outline="white", width=2 if r == 8 else 0)
    return img


def beats():
    """Every chapter's diagram, as (start state, [(beat, [hop states], final state)]), chained from an empty diagram."""
    state, out = initial(), []
    for ch in CHAPTERS:
        state = settle(state, ch)
        start, steps = state, []
        for _, beat in ch["steps"]:
            hops = []
            for edge in beat.get("hops", []):
                target = EDGES[edge].split(" -> ")[1]
                state = apply(state, {edge: "on", target: "new"})
                hops.append(state)
            passed = {k: "ok" for k, v in state["cls"].items() if hops and v in ("new", "on") and k != "who"}   # what the request went through
            state = apply(state, {**passed, **beat.get("set", {})}, beat.get("labels"))
            steps.append((beat, hops, state))
        out.append((start, steps))
    return out


# ---- the tapes ---------------------------------------------------------------------------------------------------------------------------

def tapes():
    for n, ch in enumerate(CHAPTERS, 1):
        prompt = f"/{ch['user']} \\$\\s*$/"
        lines = ["Source assets/demo/settings.tape", f"Output assets/demo/out/{n}.mp4", "",
                 "Hide", f'Type "source assets/demo/env.sh {ch["user"]}"', "Enter", f"Wait@3m {prompt}", "Show", "Sleep 800ms"]
        for i, (cmd, _) in enumerate(ch["steps"]):
            speed = "25ms" if len(cmd) > 60 else "40ms"
            lines += ["", f"Type@{speed} `{cmd}`", "Sleep 400ms",
                      "Hide", "Enter", f"Wait@20m {prompt}", "Show",       # the command runs off camera: its answer appears at once
                      "Sleep 3.5s" if i == len(ch["steps"]) - 1 else "Sleep 2.2s"]
        (OUT / f"{n}.tape").write_text("\n".join(lines) + "\n")


# ---- composing a scene -------------------------------------------------------------------------------------------------------------------

def probe(video, entry):
    return subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", entry, "-of", "csv=p=0", str(video)],
                          check=True, capture_output=True, text=True).stdout.strip()


def answers(video):
    """When each command's answer appears: frames where much of the terminal changes at once (typing changes a character at a time)."""
    w, h = 350, None
    w0, h0 = map(int, probe(video, "stream=width,height").split(","))
    h = round(h0 * w / w0)
    raw = subprocess.run(["ffmpeg", "-v", "error", "-i", str(video), "-vf", f"fps={FPS},scale={w}:{h},format=gray", "-f", "rawvideo", "-"],
                         check=True, capture_output=True).stdout
    size, times, prev = w * h, [], None
    for i in range(len(raw) // size):
        im = Image.frombytes("L", (w, h), raw[i * size:(i + 1) * size])
        if prev is not None and i / FPS > 0.3:
            changed = ImageChops.difference(im, prev).point(lambda p: 255 if p > 40 else 0).histogram()[255]
            if changed > 150 and (not times or i / FPS - times[-1] > 0.5):
                times.append(i / FPS)
        prev = im
    return times


def scene(n):
    ch, (start, steps) = CHAPTERS[n - 1], beats()[n - 1]
    clip = OUT / f"{n}.mp4"
    found = answers(clip)
    if len(found) != len(steps):
        sys.exit(f"chapter {n}: expected {len(steps)} answers in {clip.name}, found {len(found)} at {found}")

    # Hold the terminal just before each answer while the diagram moves, then let the answer appear.
    holds = [len(beat.get("hops", [])) * HOP + 0.3 if beat.get("hops") else APPEAR for beat, _, _ in steps]
    schedule, packets, shift = [(0.0, frame(start), 0.0)], [], 0.0
    for (beat, hops, final), t, hold in zip(steps, found, holds):
        s = t + shift
        if hops:
            # The request's time on each arrow follows the arrow's length (at least a moment), HOP per arrow on average.
            paths = [arrows(h)[edge] for edge, h in zip(beat["hops"], hops)]
            lengths = [max(sum(math.dist(a, b) for a, b in zip(pts, pts[1:])), 60) for pts in paths]
            starts = [s + len(hops) * HOP * sum(lengths[:i]) / sum(lengths) for i in range(len(hops) + 1)]
            schedule += [(starts[i + 1] - 0.08, frame(h), 0.12) for i, h in enumerate(hops)]   # the path lights up as the request arrives
            schedule.append((s + hold, frame(final), 0.2))
            packets += [(starts[i], starts[i + 1], pts) for i, pts in enumerate(paths)]
        else:
            schedule.append((s, frame(final), APPEAR * 0.7))
            paths = arrows(final)
            packets += [(s, s + APPEAR, paths[e]) for e, c in beat.get("set", {}).items() if c == "on" and e in paths]
        shift += hold
    duration = float(probe(clip, "format=duration")) + shift

    cuts = [0.0, *found]
    parts = len(cuts)
    graph = [f"[1:v]split={parts}" + "".join(f"[s{i}]" for i in range(parts))]
    for i in range(parts):
        end = f":end={cuts[i + 1]}" if i + 1 < parts else ""
        hold = f",tpad=stop_mode=clone:stop_duration={holds[i]}" if i + 1 < parts else ""
        graph.append(f"[s{i}]trim=start={cuts[i]}{end},setpts=PTS-STARTPTS{hold}[p{i}]")
    graph.append("".join(f"[p{i}]" for i in range(parts)) + f"concat=n={parts}:v=1:a=0,fps={FPS},scale={WIDTH}:-2,setsar=1[t]")
    graph.append("[0:v][t]vstack=inputs=2:shortest=1[v]")

    ff = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{WIDTH}x{DIAGRAM_H}", "-r", str(FPS),
                           "-i", "-", "-i", str(clip), "-filter_complex", ";".join(graph), "-map", "[v]",
                           "-c:v", "libx264", "-pix_fmt", "yuv420p", "-r", str(FPS), str(OUT / f"scene{n}.mp4")], stdin=subprocess.PIPE)
    images, prev_img, idx = {}, None, 0
    load = lambda p: images.setdefault(p, Image.open(p).convert("RGB"))
    for i in range(int(duration * FPS) + FPS):
        t = i / FPS
        while idx + 1 < len(schedule) and schedule[idx + 1][0] <= t:
            idx += 1
        at, png, fade = schedule[idx]
        img = load(png)
        if idx > 0 and fade and t - at < fade:
            img = Image.blend(load(schedule[idx - 1][1]), img, (t - at) / fade)
        try:
            ff.stdin.write(draw_packets(img, packets, t).tobytes())
        except BrokenPipeError:   # the terminal clip ended: ffmpeg has all it needs
            break
    try:
        ff.stdin.close()
    except BrokenPipeError:
        pass
    if ff.wait():
        sys.exit(f"chapter {n}: ffmpeg failed")
    print(f"out/scene{n}.mp4  answers at {', '.join(f'{t:.1f}s' for t in found)}")


def transition(old, new, p, blank):
    """One frame between chapters, p from 0 to 1. The title dips to white, so two titles never overlap; the diagram, whose boxes stay put,
    crossfades; the terminal's text fades out to an empty terminal, then the new chapter's fades in."""
    title, term = TITLE_H, DIAGRAM_H
    via = lambda a, b, mid: Image.blend(a, mid, p * 2) if p < 0.5 else Image.blend(mid, b, p * 2 - 1)
    frame = Image.blend(old, new, p)
    box = (0, 0, WIDTH, title)
    frame.paste(via(old.crop(box), new.crop(box), Image.new("RGB", (WIDTH, title), "white")), box)
    box = (0, term, WIDTH, old.height)
    frame.paste(via(old.crop(box), new.crop(box), blank.crop(box)), box)
    return frame


def join():
    """The chapters in one video, each turning into the next (see transition), then the GIF."""
    scenes = [OUT / f"scene{n}.mp4" for n in range(1, len(CHAPTERS) + 1)]
    w, h = map(int, probe(scenes[0], "stream=width,height").split(","))
    size, k = w * h * 3, round(FADE * FPS)
    enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{w}x{h}", "-r", str(FPS), "-i", "-",
                            "-c:v", "libx264", "-crf", "20", "-pix_fmt", "yuv420p", str(OUT / "perauth-demo.mp4")], stdin=subprocess.PIPE)
    tail = []                                                  # the last k frames of the chapter before, held back for the transition
    for n, scene in enumerate(scenes):
        dec = subprocess.Popen(["ffmpeg", "-v", "error", "-i", str(scene), "-f", "rawvideo", "-pix_fmt", "rgb24", "-"], stdout=subprocess.PIPE)
        held, i = [], 0
        while (raw := dec.stdout.read(size)) and len(raw) == size:
            img = Image.frombytes("RGB", (w, h), raw)
            if i < len(tail):                                  # this chapter's first frames, turning out of the last one's
                if i == 0:
                    blank = img.copy()
                    ImageDraw.Draw(blank).rectangle(TERMINAL_TEXT, fill=TERMINAL_BG)
                img = transition(tail[i], img, (i + 1) / (len(tail) + 1), blank)
            held.append(img)
            if len(held) > k:
                enc.stdin.write(held.pop(0).tobytes())
            i += 1
        dec.wait()
        tail = held if n + 1 < len(scenes) else []
        for img in ([] if tail else held):
            enc.stdin.write(img.tobytes())
    enc.stdin.close()
    if enc.wait():
        sys.exit("join: ffmpeg failed")
    subprocess.run(["ffmpeg", "-v", "error", "-y", "-i", str(OUT / "perauth-demo.mp4"), "-vf",
                    f"setpts=PTS/{GIF_SPEED},fps=12,scale=1200:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=96:stats_mode=diff[p];"
                    "[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle",
                    str(HERE / "perauth-demo.gif")], check=True)
    site = HERE.parent.parent / "docs" / "assets" / "images"
    if site.is_dir():
        shutil.copyfile(HERE / "perauth-demo.gif", site / "perauth-demo.gif")   # the docs site's home page shows it too


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "tapes":
        tapes()
    elif cmd == "frames":
        for start, steps in beats():
            frame(start)
            for _, hops, final in steps:
                [frame(h) for h in hops]
                frame(final)
        print(f"{len(list((OUT / 'frames').glob('*.d2')))} diagram frames in out/frames")
    elif cmd == "scene":
        scene(int(sys.argv[2]))
    elif cmd == "join":
        join()
    else:
        sys.exit(__doc__)
