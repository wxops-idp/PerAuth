//go:build e2e

package tests

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The sandbox: two team namespaces, personas whose teams may write in both (so only a policy stops a cross-team write), the platform team, and fixtures.
const policySandbox = `
apiVersion: v1
kind: Namespace
metadata: {name: sbx-a, labels: {wxops.cloud/tenant-namespace: "true", wxops.cloud/owner: team-a}}
---
apiVersion: v1
kind: Namespace
metadata: {name: sbx-b, labels: {wxops.cloud/tenant-namespace: "true", wxops.cloud/owner: team-b, wxops.cloud/environment: prod}}
---
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: sbx-teams}
spec:
  description: Teams a and b, owners in both sandbox namespaces
  members:
    teams: ["acme:team-a", "acme:team-b", "acme:team-a-ops"]
    owners: [{team: "acme:team-a-ops", owner: team-a}]
  bindings: [{role: wxops:persona-owners, scope: namespaces, namespaces: [sbx-a, sbx-b]}]
---
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: sbx-platform}
spec:
  description: The platform team
  members: {teams: ["acme:platform"]}
  bindings: [{role: wxops:persona-platform, scope: namespaces, namespaces: [sbx-a, sbx-b]}]
---
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: sbx-prod}
spec:
  description: Trusted with prod
  environments: [prod]
  members: {users: [bob]}
---
# Its binding can never be applied; it is exempt all the same.
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata: {name: sbx-stuck}
spec:
  description: Exempt, with a binding in a namespace that does not exist
  members:
    teams: ["acme:stuck"]
    owners: [{team: "acme:stuck", owner: team-a}]
  bindings: [{role: wxops:persona-platform, scope: namespaces, namespaces: [sbx-missing]}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: sbx-stuck, namespace: sbx-a}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: admin}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: Group, name: "acme:stuck"}]
---
apiVersion: v1
kind: ConfigMap
metadata: {name: guarded, namespace: sbx-a, labels: {wxops.cloud/owner: team-a, wxops.cloud/protected: "true"}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: seal-a, namespace: sbx-a, labels: {wxops.cloud/owner: team-a}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: seal-b, namespace: sbx-b, labels: {wxops.cloud/owner: team-b}}
---
apiVersion: v1
kind: ServiceAccount
metadata: {name: a-runner, namespace: sbx-a, labels: {wxops.cloud/owner: team-a}}
---
apiVersion: v1
kind: ServiceAccount
metadata: {name: b-runner, namespace: sbx-a, labels: {wxops.cloud/owner: team-b}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: scaled, namespace: sbx-a}
spec: {replicas: 0, selector: {matchLabels: {app: x}}, template: {metadata: {labels: {app: x}}, spec: {containers: [{name: c, image: nginx}]}}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: scaled, namespace: sbx-b}
spec: {replicas: 0, selector: {matchLabels: {app: x}}, template: {metadata: {labels: {app: x}}, spec: {containers: [{name: c, image: nginx}]}}}
---
# Test-only: both teams may scale, which no PerAuth role grants, so a policy is what stops them.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: sbx-scaler}
rules: [{apiGroups: [apps], resources: [deployments/scale], verbs: [update, patch]}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: sbx-scaler}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: sbx-scaler}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: Group, name: "acme:team-a"}, {apiGroup: rbac.authorization.k8s.io, kind: Group, name: "acme:team-b"}]
---
# Test-only: team-b may write Namespaces, so namespace-guard is what stops it.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: sbx-namespace-editor}
rules: [{apiGroups: [""], resources: [namespaces], verbs: [create, update, patch, delete]}]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: sbx-namespace-editor}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: sbx-namespace-editor}
subjects: [{apiGroup: rbac.authorization.k8s.io, kind: Group, name: "acme:team-b"}]
`

// The guardrails every engine runs; the kyverno engine adds owner-stamp and sa-guard.
var sharedPolicies = map[string]string{
	"sbx-owner-seal":      "{template: owner-seal, scmOrgs: [acme], exemptPersonaRef: {name: sbx-platform}}",
	"sbx-secret-guard":    "{template: secret-guard, scmOrgs: [acme], exemptPersonaRef: {name: sbx-stuck}}",
	"sbx-protected":       "{template: protected, scmOrgs: [acme], exemptPersonaRef: {name: sbx-platform}}",
	"sbx-rbac-guard":      "{template: rbac-guard, scmOrgs: [acme]}",
	"sbx-namespace-guard": "{template: namespace-guard, scmOrgs: [acme], exemptPersonaRef: {name: sbx-platform}}",
	"sbx-env-gate":        "{template: env-gate, scmOrgs: [acme], personaRef: {name: sbx-prod}, environments: [prod], exemptPersonaRef: {name: sbx-platform}}",
}
var kyvernoPolicies = map[string]string{
	"sbx-owner-stamp": "{template: owner-stamp, scmOrgs: [acme]}",
	"sbx-sa-guard":    "{template: sa-guard, scmOrgs: [acme]}",
}

var (
	alice = []string{"--as=alice", "--as-group=acme:team-a"}
	bob   = []string{"--as=bob", "--as-group=acme:team-b"}
	dan   = []string{"--as=dan", "--as-group=acme:team-b"}
	carol = []string{"--as=carol", "--as-group=acme:team-a-ops"}
	paula = []string{"--as=paula", "--as-group=acme:platform"}
	stan  = []string{"--as=stan", "--as-group=acme:stuck"}
	admin = []string{}
)

// attempt runs a request as a server-side dry run — admission runs, nothing is written — and says who decided: allow, policy or rbac.
func attempt(who []string, stdin string, args ...string) string {
	cmd := exec.Command("kubectl", append(append(args, "--dry-run=server"), who...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return verdict(string(out), err)
}

// verdict says who decided a request: allow, policy (admission) or rbac.
func verdict(out string, err error) string {
	switch {
	case err == nil:
		return "allow"
	case strings.Contains(out, "ValidatingAdmissionPolicy"), strings.Contains(out, "denied the request"):
		return "policy"
	case strings.Contains(out, "is forbidden"):
		return "rbac"
	default:
		return "error: " + strings.TrimSpace(out)
	}
}

func apply(t *testing.T, manifest string) {
	t.Helper()
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
}

func policiesFor(engine string, set map[string]string) (string, []string) {
	var docs, names []string
	for name, spec := range set {
		docs = append(docs, fmt.Sprintf("apiVersion: wxops.cloud/v1alpha1\nkind: XPolicy\nmetadata: {name: %s}\nspec: %s", name, strings.Replace(spec, "{", "{engine: "+engine+", ", 1)))
		names = append(names, "xpolicy/"+name)
	}
	return strings.Join(docs, "\n---\n"), names
}

// until retries a check until it holds: the API server and Kyverno pick up a policy change within seconds, not at once.
func until(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within 90s", what)
		}
		time.Sleep(2 * time.Second)
	}
}

type row struct {
	name  string
	who   []string
	stdin string
	args  []string
	want  string
}

var sharedRows = []row{
	{"owner-seal: alice writes in the namespace her team owns", alice, "", []string{"create", "configmap", "a1", "-n", "sbx-a"}, "allow"},
	{"owner-seal: alice cannot write in team-b's namespace, though her role allows it", alice, "", []string{"create", "configmap", "a2", "-n", "sbx-b"}, "policy"},
	{"owner-seal: alice cannot relabel her team's object to another team", alice, "", []string{"label", "configmap", "seal-a", "-n", "sbx-a", "wxops.cloud/owner=team-b", "--overwrite"}, "policy"},
	{"owner-seal: alice cannot delete team-b's object", alice, "", []string{"delete", "configmap", "seal-b", "-n", "sbx-b"}, "policy"},
	{"owner-seal: an owner mapping lets carol write where team-a owns", carol, "", []string{"create", "configmap", "c1", "-n", "sbx-a"}, "allow"},
	{"owner-seal: … and not where team-b owns", carol, "", []string{"create", "configmap", "c2", "-n", "sbx-b"}, "policy"},
	{"owner-seal: the platform persona is exempt", paula, "", []string{"create", "configmap", "p1", "-n", "sbx-b"}, "allow"},
	{"owner-seal: a non-SCM user is never checked", admin, "", []string{"create", "configmap", "x1", "-n", "sbx-b"}, "allow"},
	{"secret-guard: a team cannot write Secrets — RBAC refuses first", alice, "", []string{"create", "secret", "generic", "s1", "-n", "sbx-a", "--from-literal=k=v"}, "rbac"},
	{"secret-guard: the platform persona may, but the policy does not exempt it", paula, "", []string{"create", "secret", "generic", "s2", "-n", "sbx-a", "--from-literal=k=v"}, "policy"},
	{"secret-guard: a persona whose binding cannot be applied is still exempt", stan, "", []string{"create", "secret", "generic", "s3", "-n", "sbx-a", "--from-literal=k=v"}, "allow"},
	{"protected: alice cannot change a protected object her team owns", alice, "", []string{"label", "configmap", "guarded", "-n", "sbx-a", "note=alice", "--overwrite"}, "policy"},
	{"protected: the platform persona may", paula, "", []string{"label", "configmap", "guarded", "-n", "sbx-a", "note=paula", "--overwrite"}, "allow"},
	{"rbac-guard: even admin-in-namespace may not write RoleBindings by hand", paula, "", []string{"create", "rolebinding", "rb", "-n", "sbx-a", "--clusterrole=view", "--group=acme:team-a"}, "policy"},
	{"namespace-guard: bob cannot relabel a namespace's owner", bob, "", []string{"label", "namespace", "sbx-a", "wxops.cloud/owner=team-b", "--overwrite"}, "policy"},
	{"namespace-guard: bob may add an unrelated label", bob, "", []string{"label", "namespace", "sbx-b", "note=bob", "--overwrite"}, "allow"},
	{"env-gate: dan, team-b but not trusted with prod, cannot write in prod", dan, "", []string{"create", "configmap", "d1", "-n", "sbx-b"}, "policy"},
	{"env-gate: bob, trusted with prod, may", bob, "", []string{"create", "configmap", "b1", "-n", "sbx-b"}, "allow"},
	{"owner-seal: alice scales a workload in the namespace her team owns", alice, "", []string{"scale", "deployment", "scaled", "-n", "sbx-a", "--replicas=1"}, "allow"},
	{"owner-seal: bob cannot scale team-a's workload", bob, "", []string{"scale", "deployment", "scaled", "-n", "sbx-a", "--replicas=1"}, "policy"},
	{"env-gate: dan cannot scale a workload in prod", dan, "", []string{"scale", "deployment", "scaled", "-n", "sbx-b", "--replicas=1"}, "policy"},
	{"env-gate: bob, trusted with prod, may", bob, "", []string{"scale", "deployment", "scaled", "-n", "sbx-b", "--replicas=1"}, "allow"},
}

func deployment(sa string) string {
	return `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"sa-` + sa + `","namespace":"sbx-a"},"spec":{"selector":{"matchLabels":{"app":"x"}},
	  "template":{"metadata":{"labels":{"app":"x"}},"spec":{"serviceAccountName":"` + sa + `","containers":[{"name":"c","image":"nginx"}]}}}}`
}

var kyvernoRows = []row{
	{"sa-guard: alice may run as a ServiceAccount her team owns", alice, deployment("a-runner"), []string{"create", "-f", "-"}, "allow"},
	{"sa-guard: alice cannot run as team-b's ServiceAccount", alice, deployment("b-runner"), []string{"create", "-f", "-"}, "policy"},
	{"sa-guard: the default ServiceAccount is always allowed", alice, deployment("default"), []string{"create", "-f", "-"}, "allow"},
}

func run(t *testing.T, rows []row) {
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := attempt(r.who, r.stdin, r.args...); got != r.want {
				t.Errorf("kubectl %s %v = %s, want %s", strings.Join(r.args, " "), r.who, got, r.want)
			}
		})
	}
}

func TestXPolicyGuardrails(t *testing.T) {
	apply(t, policySandbox)
	t.Cleanup(func() {
		_ = exec.Command("kubectl", "delete", "xpersona", "sbx-teams", "sbx-platform", "sbx-prod", "sbx-stuck", "--wait").Run()
		_ = exec.Command("kubectl", "delete", "clusterrolebinding,clusterrole", "sbx-namespace-editor", "sbx-scaler", "--ignore-not-found").Run()
		_ = exec.Command("kubectl", "delete", "namespace", "sbx-a", "sbx-b", "--wait", "--timeout=2m").Run()
	})
	for _, p := range []string{"sbx-teams", "sbx-platform", "sbx-prod"} {
		kubectl(t, "wait", "--for=jsonpath={.status.ready}=true", "xpersona/"+p, "--timeout=3m")
	}

	for _, engine := range []string{"vap", "kyverno"} {
		t.Run(engine, func(t *testing.T) {
			set := map[string]string{}
			for k, v := range sharedPolicies {
				set[k] = v
			}
			if engine == "kyverno" {
				if exec.Command("kubectl", "get", "crd", "validatingpolicies.policies.kyverno.io").Run() != nil {
					t.Skip("Kyverno is not installed — make kyverno")
				}
				for k, v := range kyvernoPolicies {
					set[k] = v
				}
			}
			manifest, names := policiesFor(engine, set)
			apply(t, manifest)
			t.Cleanup(func() {
				_ = exec.Command("kubectl", append([]string{"delete", "--wait"}, names...)...).Run()
				until(t, "policies removed", func() bool { return attempt(alice, "", "create", "configmap", "probe", "-n", "sbx-b") == "allow" })
			})
			kubectl(t, append([]string{"wait", "--for=jsonpath={.status.ready}=true", "--timeout=3m"}, names...)...)
			until(t, "owner-seal in force", func() bool { return attempt(alice, "", "create", "configmap", "probe", "-n", "sbx-b") == "policy" })

			run(t, sharedRows)
			if engine == "kyverno" {
				run(t, kyvernoRows)
				t.Run("owner-stamp: an object created without an owner takes its namespace's", func(t *testing.T) {
					out, err := exec.Command("kubectl", append([]string{"create", "configmap", "stamped", "-n", "sbx-a", "--dry-run=server",
						"-o", "jsonpath={.metadata.labels.wxops\\.cloud/owner}"}, alice...)...).CombinedOutput()
					if err != nil || string(out) != "team-a" {
						t.Errorf("owner = %q (%v); want team-a", out, err)
					}
				})
			}
		})
	}
}
