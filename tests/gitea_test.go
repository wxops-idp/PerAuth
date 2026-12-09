//go:build e2e

package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A throwaway Gitea in the cluster: no external Git host is needed.
const gitea = `
apiVersion: v1
kind: Namespace
metadata: {name: scm-e2e}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: gitea, namespace: scm-e2e}
spec:
  selector: {matchLabels: {app: gitea}}
  template:
    metadata: {labels: {app: gitea}}
    spec:
      containers:
        - name: gitea
          image: gitea/gitea:28.3.0-rootless
          ports: [{containerPort: 3000}]
          env:
            - {name: GITEA__security__INSTALL_LOCK, value: "true"}
            - {name: GITEA__database__DB_TYPE, value: sqlite3}
            - {name: GITEA__server__ROOT_URL, value: "http://gitea.scm-e2e.svc:3000/"}
            - {name: GITEA__service__DISABLE_REGISTRATION, value: "true"}
          readinessProbe: {httpGet: {path: /api/healthz, port: 3000}}
---
apiVersion: v1
kind: Service
metadata: {name: gitea, namespace: scm-e2e}
spec:
  selector: {app: gitea}
  ports: [{port: 3000, targetPort: 3000}]
`

// giteaAPI calls Gitea's API through a port-forward, as the admin.
type giteaAPI struct {
	base, token string
}

func (g giteaAPI) post(t *testing.T, path string, body any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, g.base+"/api/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "token "+g.token)
	rsp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer func() { _ = rsp.Body.Close() }()
	var out bytes.Buffer
	_, _ = out.ReadFrom(rsp.Body)
	if rsp.StatusCode >= 300 {
		t.Fatalf("POST %s: %s %s", path, rsp.Status, out.String())
	}
	var m map[string]any
	_ = json.Unmarshal(out.Bytes(), &m)
	return m
}

// startGitea runs a throwaway Gitea in scm-e2e with an admin and its token, and an org acme with the given teams. The test's token can write
// (it sets Gitea up); PerAuth only ever reads. The namespace goes last, after anything the caller cleans up.
func startGitea(t *testing.T, teams ...string) giteaAPI {
	t.Helper()
	apply(t, gitea)
	t.Cleanup(func() { _ = exec.Command("kubectl", "delete", "namespace", "scm-e2e", "--wait", "--timeout=2m").Run() })
	kubectl(t, "rollout", "status", "-n", "scm-e2e", "deployment/gitea", "--timeout=3m")

	cli := func(args ...string) string {
		return strings.TrimSpace(kubectl(t, append([]string{"exec", "-n", "scm-e2e", "deploy/gitea", "--", "gitea"}, args...)...))
	}
	cli("admin", "user", "create", "--username", "perauth", "--password", fmt.Sprintf("e2e-%d-Aa!", rand.Int()), "--email", "perauth@example.com",
		"--admin", "--must-change-password=false")
	token := cli("admin", "user", "generate-access-token", "--username", "perauth", "--token-name", "e2e", "--scopes",
		"write:organization,write:user", "--raw")

	api := giteaAPI{base: portForward(t, "scm-e2e", "svc/gitea", 3000, "/api/v1/version"), token: token}
	api.post(t, "/orgs", map[string]any{"username": "acme"})
	for _, team := range teams {
		api.post(t, "/orgs/acme/teams", map[string]any{"name": team, "permission": "read", "units": []string{"repo.code"}})
	}
	return api
}

// portForward forwards a free local port to a Service and waits until path answers 200. It returns the local base URL.
func portForward(t *testing.T, namespace, service string, port int, path string) string {
	t.Helper()
	var base string
	until(t, service+" reachable", func() bool {
		base = tryPortForward(t, namespace, service, port, path, 10*time.Second)
		return base != ""
	})
	return base
}

// tryPortForward is one attempt: a fresh port-forward, given up after wait. A port-forward follows one pod, so after a restart only a new one works.
func tryPortForward(t *testing.T, namespace, service string, port int, path string, wait time.Duration) string {
	t.Helper()
	local := 20000 + rand.Intn(10000)
	cmd := exec.Command("kubectl", "port-forward", "-n", namespace, service, fmt.Sprintf("%d:%d", local, port))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	base := fmt.Sprintf("http://127.0.0.1:%d", local)
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(time.Second) {
		if rsp, err := http.Get(base + path); err == nil {
			_ = rsp.Body.Close()
			if rsp.StatusCode == http.StatusOK {
				return base
			}
		}
	}
	_ = cmd.Process.Kill()
	return ""
}
