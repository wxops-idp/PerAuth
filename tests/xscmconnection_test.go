//go:build e2e

package tests

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func connectionStatus(t *testing.T) map[string]any {
	t.Helper()
	var s map[string]any
	_ = json.Unmarshal([]byte(kubectl(t, "get", "xscmconnection", "gitea-e2e", "-o", "jsonpath={.status}")), &s)
	return s
}

func TestXScmConnectionDiscoversTeamsReadOnly(t *testing.T) {
	api := startGitea(t, "payment", "search")
	t.Cleanup(func() {
		// The connection's Workspaces go before the token they read.
		_ = exec.Command("kubectl", "delete", "xscmconnection", "gitea-e2e", "--wait", "--timeout=3m").Run()
		_ = exec.Command("kubectl", "wait", "--for=delete", "workspaces.opentofu.upbound.io", "-l", "wxops.cloud/scm-connection=gitea-e2e", "--timeout=2m").Run()
	})
	token := api.token

	apply(t, fmt.Sprintf(`
apiVersion: v1
kind: Secret
metadata: {name: gitea-token, namespace: scm-e2e}
stringData: {token: %q}
---
apiVersion: wxops.cloud/v1alpha1
kind: XScmConnection
metadata: {name: gitea-e2e}
spec:
  vendor: gitea
  baseURL: http://gitea.scm-e2e.svc:3000
  credentials: {secretRef: {namespace: scm-e2e, name: gitea-token}}
  discovery: {orgs: [acme], maxTeams: 2}
`, token))
	if out, err := exec.Command("kubectl", "wait", "--for=jsonpath={.status.ready}=true", "xscmconnection/gitea-e2e", "--timeout=5m").CombinedOutput(); err != nil {
		ws, _ := exec.Command("kubectl", "get", "workspaces.opentofu.upbound.io", "-l", "wxops.cloud/scm-connection=gitea-e2e",
			"-o", "jsonpath={range .items[*]}{.metadata.name}: {range .status.conditions[*]}{.type}={.status} {.reason} {.message}; {end}{\"\\n\"}{end}").CombinedOutput()
		xr, _ := exec.Command("kubectl", "get", "xscmconnection", "gitea-e2e", "-o", "jsonpath={.status}").CombinedOutput()
		t.Fatalf("XScmConnection not ready: %s\nWorkspaces: %s\nstatus: %s", out, ws, xr)
	}

	t.Run("every team of the org is counted, and the list is capped", func(t *testing.T) {
		org := connectionStatus(t)["orgs"].([]any)[0].(map[string]any)
		if org["name"] != "acme" || org["teamCount"] != float64(3) || org["truncated"] != true || len(org["teams"].([]any)) != 2 {
			t.Errorf("org = %v; want acme with 3 teams (Owners, payment, search), 2 listed, truncated", org)
		}
	})
	t.Run("a team becomes the login group <org>:<team>", func(t *testing.T) {
		teams := connectionStatus(t)["orgs"].([]any)[0].(map[string]any)["teams"].([]any)
		var groups []string
		for _, team := range teams {
			groups = append(groups, team.(map[string]any)["group"].(string))
		}
		if strings.Join(groups, ",") != "acme:Owners,acme:payment" {
			t.Errorf("groups = %v; want acme:Owners, acme:payment", groups)
		}
	})
	t.Run("a team prefix narrows the teams", func(t *testing.T) {
		kubectl(t, "patch", "xscmconnection", "gitea-e2e", "--type=merge", "-p", `{"spec":{"discovery":{"teamPrefix":"pay"}}}`)
		deadline := time.Now().Add(5 * time.Minute)
		for {
			orgs, _ := connectionStatus(t)["orgs"].([]any)
			if len(orgs) == 1 && orgs[0].(map[string]any)["teamCount"] == float64(1) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("status = %v; want only payment within 5m", connectionStatus(t))
			}
			time.Sleep(5 * time.Second)
		}
	})
}
