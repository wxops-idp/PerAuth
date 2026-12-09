//go:build e2e

package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// session is one person logged in for real: Pinniped's password login, through the Supervisor and Dex, to the impersonation proxy.
type session struct {
	user, password, kubeconfig string
}

// login writes a kubeconfig that asks for the impersonation proxy explicitly — on kind the Concierge also offers client certificates signed by
// the cluster's CA, which would bypass it — with its own session and credential caches, so no login is ever reused for someone else.
func login(t *testing.T, user, password string) session {
	t.Helper()
	dir := t.TempDir()
	out, err := exec.Command("pinniped", "get", "kubeconfig", "--concierge-mode", "ImpersonationProxy", "--upstream-identity-provider-flow", "cli_password",
		"--oidc-session-cache", filepath.Join(dir, "sessions.yaml"), "--credential-cache", filepath.Join(dir, "credentials.yaml")).Output()
	if err != nil {
		t.Fatalf("pinniped get kubeconfig: %v", err)
	}
	kubeconfig := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(kubeconfig, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return session{user: user, password: password, kubeconfig: kubeconfig}
}

// do runs kubectl as the session's person; nothing here impersonates.
func (s session) do(stdin string, args ...string) (string, error) {
	cmd := exec.Command("kubectl", append([]string{"--kubeconfig", s.kubeconfig}, args...)...)
	cmd.Env = append(os.Environ(), "PINNIPED_USERNAME="+s.user, "PINNIPED_PASSWORD="+s.password)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// whoami is the user and groups the API server sees for the session, or "" while the login does not work yet.
func (s session) whoami() (string, []string) {
	out, err := s.do("", "auth", "whoami", "-o", "json")
	if err != nil {
		return "", nil
	}
	var r struct {
		Status struct {
			UserInfo struct {
				Username string   `json:"username"`
				Groups   []string `json:"groups"`
			} `json:"userInfo"`
		} `json:"status"`
	}
	if json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &r) != nil {
		return "", nil
	}
	return r.Status.UserInfo.Username, r.Status.UserInfo.Groups
}

const sessionManifest = `apiVersion: wxops.cloud/v1alpha1
kind: XDexConnection
metadata: {name: session-e2e}
spec: {issuer: %ISSUER%}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexStaticPassword
metadata: {name: session-alice}
spec: {connectionRef: {name: session-e2e}, email: session-alice@example.com, username: session-alice, groups: ["e2e:platform"]}
---
apiVersion: wxops.cloud/v1alpha1
kind: XDexStaticPassword
metadata: {name: session-bob}
spec: {connectionRef: {name: session-e2e}, email: session-bob@example.com, username: session-bob, groups: ["e2e:payments"]}
---
apiVersion: v1
kind: Namespace
metadata: {name: session-e2e, labels: {wxops.cloud/tenant-namespace: "true", wxops.cloud/owner: payments}}
---
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: session-payments}
spec: {description: e2e, members: {teams: ["e2e:payments"]}, bindings: [{role: "wxops:persona-owners", scope: owned}]}
---
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: session-platform}
spec: {description: e2e, members: {teams: ["e2e:platform"]}, bindings: [{role: "wxops:platform-admin", scope: cluster},
  {role: "wxops:persona-platform", scope: namespaces, namespaces: [session-e2e]}]}
---
apiVersion: wxops.cloud/v1alpha1
kind: XPolicy
metadata: {name: session-protected}
spec: {template: protected, mode: Deny, scmOrgs: [e2e], exemptPersonaRef: {name: session-platform}}
`

func TestRealSessionsGetExactlyWhatTheirGroupsAllow(t *testing.T) {
	if _, err := exec.LookPath("pinniped"); err != nil {
		t.Skip("the pinniped CLI is not installed")
	}
	if exec.Command("kubectl", "get", "jwtauthenticator", "dex-jwt-authenticator").Run() != nil {
		t.Skip("Pinniped is not installed — make production")
	}

	apply(t, strings.Replace(sessionManifest, "%ISSUER%", liveIssuer(t), 1))
	t.Cleanup(func() {
		_ = exec.Command("kubectl", "delete", "--wait", "--ignore-not-found", "xpolicy/session-protected", "xpersona/session-payments",
			"xpersona/session-platform", "xdexstaticpassword/session-alice", "xdexstaticpassword/session-bob", "xdexconnection/session-e2e",
			"namespace/session-e2e").Run()
	})
	kubectl(t, "wait", "--for=jsonpath={.status.ready}=true", "--timeout=5m", "xdexstaticpassword/session-alice", "xdexstaticpassword/session-bob",
		"xpersona/session-payments", "xpersona/session-platform", "xpolicy/session-protected")
	kubectl(t, "create", "deployment", "ledger", "-n", "session-e2e", "--image=busybox:1.37", "--replicas=0")
	kubectl(t, "label", "deployment", "ledger", "-n", "session-e2e", "wxops.cloud/protected=true")

	password := func(name string) string { return secretValue(t, "wxops-platform", "user-"+name+"-1", "password") }
	alice := login(t, "session-alice@example.com", password("session-alice"))
	bob := login(t, "session-bob@example.com", password("session-bob"))
	// Dex restarts to load each new user; a login works once it has.
	within(t, 3*time.Minute, "alice and bob can log in", func() bool {
		a, _ := alice.whoami()
		b, _ := bob.whoami()
		return a != "" && b != ""
	})

	t.Run("the API server sees exactly the login's user and groups, with no prefix", func(t *testing.T) {
		user, groups := bob.whoami()
		slices.Sort(groups)
		if user != "session-bob@example.com" || !slices.Equal(groups, []string{"e2e:payments", "system:authenticated"}) {
			t.Errorf("bob is %q in %v; want session-bob@example.com in [e2e:payments system:authenticated]", user, groups)
		}
	})

	t.Run("sessions go through the impersonation proxy", func(t *testing.T) {
		endpoint := kubectl(t, "get", "credentialissuer", "-o",
			`jsonpath={.items[0].status.strategies[?(@.type=="ImpersonationProxy")].frontend.impersonationProxyInfo.endpoint}`)
		server, _ := exec.Command("kubectl", "--kubeconfig", bob.kubeconfig, "config", "view", "-o", "jsonpath={.clusters[0].cluster.server}").Output()
		if endpoint == "" || string(server) != endpoint {
			t.Errorf("kubeconfig server %q; want the impersonation proxy %q", server, endpoint)
		}
		if out, _ := bob.do("", "get", "secrets", "-n", "kube-system"); !strings.Contains(out, "impersonation-proxy.concierge.pinniped.dev") {
			t.Errorf("want the refusal decided at the impersonation proxy, got: %s", out)
		}
	})

	persona := "apiVersion: wxops.cloud/v1alpha1\nkind: XPersona\nmetadata: {name: session-bob-admin}\n" +
		"spec: {description: x, members: {users: [session-bob@example.com]}, bindings: [{role: \"wxops:platform-admin\", scope: cluster}]}\n"
	for _, r := range []struct {
		name  string
		who   session
		stdin string
		args  []string
		want  string
	}{
		{"a team member writes workloads in the namespace the team owns", bob, "",
			[]string{"create", "deployment", "probe", "-n", "session-e2e", "--image=busybox:1.37", "--replicas=0"}, "allow"},
		{"and nowhere else", bob, "", []string{"create", "deployment", "probe", "-n", "kube-system", "--image=busybox:1.37", "--replicas=0"}, "rbac"},
		{"the guardrail refuses a protected object to a team member", bob, "", []string{"delete", "deployment", "ledger", "-n", "session-e2e"}, "policy"},
		{"a team member cannot make themselves a persona", bob, persona, []string{"create", "-f", "-"}, "rbac"},
		{"a team member cannot bind a role", bob, "",
			[]string{"create", "rolebinding", "me", "-n", "session-e2e", "--clusterrole=cluster-admin", "--user=session-bob@example.com"}, "rbac"},
		{"the platform team manages PerAuth's kinds", alice, "", []string{"get", "xpersonas"}, "allow"},
		{"the platform team is exempt from the guardrail", alice, "", []string{"delete", "deployment", "ledger", "-n", "session-e2e"}, "allow"},
	} {
		t.Run(r.name, func(t *testing.T) {
			args := r.args
			if args[0] != "get" {
				args = append(args, "--dry-run=server")
			}
			if got := verdict(r.who.do(r.stdin, args...)); got != r.want {
				t.Errorf("%s %v: %s; want %s", r.who.user, r.args, got, r.want)
			}
		})
	}

	t.Run("taken out of the team, a new login loses the access at once", func(t *testing.T) {
		kubectl(t, "patch", "xdexstaticpassword", "session-bob", "--type=merge", "-p", `{"spec":{"groups":["e2e:former-staff"]}}`)
		var fresh session
		within(t, 3*time.Minute, "a new login with the new groups", func() bool {
			fresh = login(t, bob.user, bob.password)
			_, groups := fresh.whoami()
			return slices.Contains(groups, "e2e:former-staff")
		})
		if got := verdict(fresh.do("", "create", "deployment", "probe", "-n", "session-e2e", "--image=busybox:1.37", "--replicas=0", "--dry-run=server")); got != "rbac" {
			t.Errorf("after leaving the team: %s; want rbac", got)
		}
	})
}
