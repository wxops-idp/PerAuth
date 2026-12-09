//go:build e2e

package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// liveIssuer is the issuer Dex runs with — make dex sets it (DEX_ISSUER), so the test reads it rather than assume it.
func liveIssuer(t *testing.T) string {
	t.Helper()
	tmpl := kubectl(t, "get", "externalsecret", "-n", "wxops-platform", "dex-config", "-o", `jsonpath={.spec.target.template.data.config\.yaml}`)
	m := regexp.MustCompile(`"issuer":"([^"]*)"`).FindStringSubmatch(tmpl)
	if m == nil {
		t.Fatal("no issuer in Dex's config ExternalSecret")
	}
	return m[1]
}

// within retries check until it holds or d passes.
func within(t *testing.T, d time.Duration, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, d)
		}
		time.Sleep(3 * time.Second)
	}
}

func secretValue(t *testing.T, namespace, name, key string) string {
	t.Helper()
	v, _ := base64.StdEncoding.DecodeString(kubectl(t, "get", "secret", "-n", namespace, name, "-o", "jsonpath={.data."+strings.ReplaceAll(key, ".", `\.`)+"}"))
	return string(v)
}

// dex opens a fresh port-forward to Dex, or returns "" — Reloader restarts Dex after every record change, which ends any earlier one, so callers retry.
func dex(t *testing.T) string {
	t.Helper()
	return tryPortForward(t, "wxops-platform", "svc/dex", 5556, "/.well-known/openid-configuration", 15*time.Second)
}

// passwordLogin asks Dex for tokens with the password grant and returns the HTTP status and the decoded ID token or error.
func passwordLogin(t *testing.T, clientID, clientSecret, email, password string) (int, map[string]any) {
	t.Helper()
	base := dex(t)
	if base == "" {
		return 0, nil
	}
	form := url.Values{"grant_type": {"password"}, "username": {email}, "password": {password}, "scope": {"openid email groups"}}
	req, _ := http.NewRequest(http.MethodPost, base+"/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, clientSecret)
	rsp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = rsp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(rsp.Body).Decode(&body)
	if tok, ok := body["id_token"].(string); ok {
		parts := strings.Split(tok, ".")
		claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
		body = map[string]any{}
		_ = json.Unmarshal(claims, &body)
	}
	return rsp.StatusCode, body
}

func TestXDexKindsLogInThroughDex(t *testing.T) {
	if exec.Command("kubectl", "get", "externalsecret", "-n", "wxops-platform", "dex-config").Run() != nil {
		t.Skip("Dex is not installed — make dex")
	}
	dexIssuer := liveIssuer(t)
	api := startGitea(t, "payment")
	app := api.post(t, "/user/applications/oauth2", map[string]any{"name": "dex", "redirect_uris": []string{dexIssuer + "/callback"}, "confidential_client": true})
	t.Cleanup(func() {
		for _, r := range []string{"xdexconnector/gitea-e2e", "xdexclient/e2e-app", "xdexstaticpassword/e2e-admin", "xdexconnection/dex-e2e", "xscmconnection/gitea-dex-e2e"} {
			_ = exec.Command("kubectl", "delete", r, "--ignore-not-found", "--wait", "--timeout=3m").Run()
		}
		_ = exec.Command("kubectl", "wait", "--for=delete", "workspaces.opentofu.upbound.io", "-l", "wxops.cloud/scm-connection=gitea-dex-e2e", "--timeout=2m").Run()
	})

	apply(t, fmt.Sprintf(`
apiVersion: v1
kind: Secret
metadata: {name: gitea-token, namespace: scm-e2e}
stringData: {token: %q}
---
apiVersion: v1
kind: Secret
metadata: {name: gitea-oauth, namespace: scm-e2e}
stringData: {client-id: %q, client-secret: %q}
---
apiVersion: wxops.cloud/v1alpha1
kind: XScmConnection
metadata: {name: gitea-dex-e2e}
spec:
  vendor: gitea
  baseURL: http://gitea.scm-e2e.svc:3000
  credentials: {secretRef: {namespace: scm-e2e, name: gitea-token}}
  discovery: {orgs: [acme], teamPrefix: pay}
  oauth: {secretRef: {namespace: scm-e2e, name: gitea-oauth}}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexConnection
metadata: {name: dex-e2e}
spec: {issuer: %q}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexConnector
metadata: {name: gitea-e2e}
spec: {connectionRef: {name: dex-e2e}, connectorID: gitea-e2e, displayName: Gitea, scmConnectionRef: {name: gitea-dex-e2e}}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexClient
metadata: {name: e2e-app}
spec:
  connectionRef: {name: dex-e2e}
  clientID: e2e-app
  redirectURIs: ["http://127.0.0.1:5555/callback"]
  deliverTo: {namespace: scm-e2e, name: e2e-app-oidc}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexStaticPassword
metadata: {name: e2e-admin}
spec: {connectionRef: {name: dex-e2e}, email: admin-e2e@example.com, username: admin-e2e, groups: ["platform:admins"]}
`, api.token, app["client_id"], app["client_secret"], dexIssuer))
	for _, r := range []string{"xdexconnection/dex-e2e", "xscmconnection/gitea-dex-e2e", "xdexconnector/gitea-e2e", "xdexclient/e2e-app", "xdexstaticpassword/e2e-admin"} {
		if out, err := exec.Command("kubectl", "wait", "--for=jsonpath={.status.ready}=true", r, "--timeout=5m").CombinedOutput(); err != nil {
			st, _ := exec.Command("kubectl", "get", r, "-o", "jsonpath={.status}").CombinedOutput()
			t.Fatalf("%s not ready: %s\nstatus: %s", r, out, st)
		}
	}
	password := secretValue(t, "wxops-platform", "user-e2e-admin-1", "password")
	clientSecret := secretValue(t, "scm-e2e", "e2e-app-oidc", "client-secret")

	t.Run("the connection reports the callback a Git host's OAuth app registers", func(t *testing.T) {
		if got := kubectl(t, "get", "xdexconnection", "dex-e2e", "-o", "jsonpath={.status.callbackURL}"); got != dexIssuer+"/callback" {
			t.Errorf("callbackURL = %q", got)
		}
	})
	t.Run("the client's credential is delivered to the application's namespace", func(t *testing.T) {
		if secretValue(t, "scm-e2e", "e2e-app-oidc", "client-id") != "e2e-app" || secretValue(t, "scm-e2e", "e2e-app-oidc", "issuer") != dexIssuer || clientSecret == "" {
			t.Error("want client-id e2e-app, the issuer and a client secret in scm-e2e/e2e-app-oidc")
		}
	})
	t.Run("a static user logs in through the client and carries its groups", func(t *testing.T) {
		var claims map[string]any
		within(t, 4*time.Minute, "password login", func() bool {
			code, body := passwordLogin(t, "e2e-app", clientSecret, "admin-e2e@example.com", password)
			claims = body
			return code == http.StatusOK
		})
		if claims["email"] != "admin-e2e@example.com" || fmt.Sprint(claims["groups"]) != "[platform:admins]" || claims["aud"] != "e2e-app" {
			t.Errorf("claims = %v; want the user, its groups, for e2e-app", claims)
		}
	})
	t.Run("a wrong client secret is refused", func(t *testing.T) {
		var code int
		within(t, 2*time.Minute, "an answer from Dex", func() bool {
			code, _ = passwordLogin(t, "e2e-app", "wrong", "admin-e2e@example.com", password)
			return code != 0
		})
		if code != http.StatusUnauthorized {
			t.Errorf("got %d; want 401 invalid_client", code)
		}
	})
	t.Run("the connector sends people to Gitea's OAuth app, admitting only the discovered teams", func(t *testing.T) {
		inConfig := func() bool {
			cfg := secretValue(t, "wxops-platform", "dex-config", "config.yaml")
			return strings.Contains(cfg, "id: gitea-e2e") && strings.Contains(cfg, "- payment")
		}
		deadline := time.Now().Add(2 * time.Minute)
		for !inConfig() {
			if time.Now().After(deadline) {
				es, _ := exec.Command("kubectl", "get", "externalsecret", "-n", "wxops-platform", "dex-config", "-o", "jsonpath={.status.conditions}").CombinedOutput()
				t.Fatalf("Dex's config has no gitea-e2e connector limited to team payment within 2m; dex-config: %s", es)
			}
			time.Sleep(3 * time.Second)
		}
		noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		var location, last string
		t.Cleanup(func() {
			if t.Failed() {
				logs, _ := exec.Command("kubectl", "logs", "-n", "wxops-platform", "deploy/dex", "--since=5m").CombinedOutput()
				t.Logf("Dex's last answer: %s\nDex's log:\n%s", last, logs)
			}
		})
		within(t, 2*time.Minute, "connector redirect", func() bool {
			q := url.Values{"client_id": {"e2e-app"}, "redirect_uri": {"http://127.0.0.1:5555/callback"}, "response_type": {"code"}, "scope": {"openid groups"}, "state": {"e2e"}}
			base := dex(t)
			if base == "" {
				return false
			}
			rsp, err := noRedirect.Get(base + "/auth/gitea-e2e?" + q.Encode())
			if err != nil {
				return false
			}
			body, _ := io.ReadAll(io.LimitReader(rsp.Body, 300))
			_ = rsp.Body.Close()
			location = rsp.Header.Get("Location")
			last = fmt.Sprintf("%s Location=%q %s", rsp.Status, location, body)
			return rsp.StatusCode == http.StatusFound
		})
		if !strings.HasPrefix(location, "http://gitea.scm-e2e.svc:3000/login/oauth/authorize?") || !strings.Contains(location, "client_id="+app["client_id"].(string)) {
			t.Errorf("Location = %q; want Gitea's authorize page with the OAuth app's client ID", location)
		}
	})
	t.Run("bumping the generation rotates the client secret", func(t *testing.T) {
		kubectl(t, "patch", "xdexclient", "e2e-app", "--type=merge", "-p", `{"spec":{"secret":{"generation":2}}}`)
		var rotated string
		within(t, 4*time.Minute, "a new delivered secret", func() bool {
			rotated = secretValue(t, "scm-e2e", "e2e-app-oidc", "client-secret")
			return rotated != "" && rotated != clientSecret
		})
		within(t, 4*time.Minute, "login with the new secret", func() bool {
			code, _ := passwordLogin(t, "e2e-app", rotated, "admin-e2e@example.com", password)
			return code == http.StatusOK
		})
		// The old Dex pod may answer until the rollout ends.
		within(t, 2*time.Minute, "the old secret refused", func() bool {
			code, _ := passwordLogin(t, "e2e-app", clientSecret, "admin-e2e@example.com", password)
			return code == http.StatusUnauthorized
		})
	})
	t.Run("deleting a user removes it from Dex", func(t *testing.T) {
		kubectl(t, "delete", "xdexstaticpassword", "e2e-admin", "--wait", "--timeout=3m")
		within(t, 3*time.Minute, "the user gone from Dex's config", func() bool {
			return !strings.Contains(secretValue(t, "wxops-platform", "dex-config", "config.yaml"), "admin-e2e@example.com")
		})
	})
}
