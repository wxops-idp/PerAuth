# Demo

`perauth-demo.gif` records PerAuth from nothing: a new kind cluster, the production stack, Gitea's teams, then Bob's and Alice's requests. Above the
terminal, the diagram builds up as each command finishes. On each request, it follows the request box by box before the answer shows.

| Chapter | Command | The diagram |
|---|---|---|
| 1 | `make run` | the cluster, Crossplane and PerAuth appear |
| 2 | `make lb traefik` | Traefik |
| 3 | `make production` | TLS, Dex and Pinniped |
| 4 | `kubectl apply` an `XScmConnection` and an `XDexConnector` | Gitea; its teams become groups |
| 5 | `kubectl apply` the personas and the guardrail | RBAC from `XPersona`, guardrails from `XPolicy` |
| 6 | bob: `kubectl auth whoami` | his login, with his team `acme:payment` |
| 7 | bob: create a Deployment in `payment-dev` | allowed |
| 8 | bob: create a Deployment in `kube-system` | refused by RBAC |
| 9 | bob: delete the protected `ledger` | refused by the guardrail |
| 10 | alice: delete the protected `ledger` | allowed: the platform team is exempt |

Every command runs for real. Bob's and Alice's requests are server-side dry runs. While a command runs, the recording skips ahead, and `make`
prints one line with how long it took; its full output goes to `out/shell/make.log`. Between chapters the title dips out, the diagram blends into its
next state, and the terminal empties before the next chapter's shell fades in.

## Build

```bash
make stop                # the demo starts from nothing; it needs Docker, kind, helm, d2, vhs (with ttyd), ffmpeg, pinniped, jq, python3 + Pillow
assets/demo/build.sh     # about 20 minutes: perauth-demo.gif here, the full-size video in out/perauth-demo.mp4
RECORD=0 assets/demo/build.sh   # re-compose the last recording after changing the diagram, without touching the cluster
FROM=4 assets/demo/build.sh     # resume recording at chapter 4, on the cluster the earlier chapters left
```

| File | What it holds |
|---|---|
| `story.py` | the chapters: their commands, and what the diagram does when each command answers. The tapes are generated from it |
| `flow.d2` | the diagram: every box and arrow, and the colours (classes) `story.py` gives them |
| `settings.tape` | the terminal's look |
| `env.sh` | each chapter's shell, set up off camera |
| `gitea.sh`, `gitea.yaml` | Gitea's org, teams and OAuth app, set up off camera before chapter 4; and what chapter 4 applies |

Some setup happens off camera, between chapters:

- Gitea's org `acme`, its teams `platform` (alice) and `payment` (bob), the OAuth app and PerAuth's read-only token, before chapter 4.
- `examples/production/03-users.yaml` and the `ledger` Deployment, before chapter 6.

Bob and Alice log in with the password login, from `XDexStaticPassword` users who carry their Gitea teams as groups: a recording cannot drive a browser.
Real people log in through the browser and Gitea. The login caches are deleted when the build ends.
