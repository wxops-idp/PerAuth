//go:build e2e

// End-to-end: an XPersona on a running control plane (`make run`) grants exactly the access it declares.
package tests

import (
	"os/exec"
	"strings"
	"testing"
)

func kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("kubectl", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// can asks the API server whether an identity may do something; RBAC only, nothing is written.
func can(identity []string, verb, resource, namespace string) bool {
	args := append([]string{"auth", "can-i", verb, resource, "-n", namespace}, identity...)
	out, _ := exec.Command("kubectl", args...).Output()
	return strings.TrimSpace(string(out)) == "yes"
}

func team(group string) []string { return []string{"--as=e2e", "--as-group=" + group} }
func user(name string) []string  { return []string{"--as=" + name} }

const namespaces = `
apiVersion: v1
kind: Namespace
metadata: {name: payment-dev, labels: {wxops.cloud/tenant-namespace: "true", wxops.cloud/owner: payment}}
---
apiVersion: v1
kind: Namespace
metadata: {name: search-dev, labels: {wxops.cloud/tenant-namespace: "true", wxops.cloud/owner: search}}
---
apiVersion: v1
kind: Namespace
metadata: {name: observability}
`

var testNamespaces = []string{"namespace/payment-dev", "namespace/search-dev", "namespace/observability"}

func TestXPersonaGrantsExactlyWhatItDeclares(t *testing.T) {
	// A namespace still terminating from an earlier run refuses new RoleBindings: wait it out first.
	_ = exec.Command("kubectl", append([]string{"wait", "--for=delete", "--timeout=2m"}, testNamespaces...)...).Run()
	apply := exec.Command("kubectl", "apply", "-f", "-")
	apply.Stdin = strings.NewReader(namespaces)
	if out, err := apply.CombinedOutput(); err != nil {
		t.Fatalf("apply namespaces: %v\n%s", err, out)
	}
	kubectl(t, "apply", "-f", "../examples/xpersona.yaml")
	t.Cleanup(func() {
		_ = exec.Command("kubectl", "delete", "xpersona", "developers", "--wait").Run()
		_ = exec.Command("kubectl", append([]string{"delete", "--wait", "--timeout=2m"}, testNamespaces...)...).Run()
	})
	kubectl(t, "wait", "--for=jsonpath={.status.ready}=true", "xpersona/developers", "--timeout=3m")

	rows := []struct {
		name                      string
		who                       []string
		verb, resource, namespace string
		want                      bool
	}{
		{"a team writes workloads in the namespace it owns", team("acme:payment"), "create", "deployments", "payment-dev", true},
		{"a team cannot write in another team's namespace", team("acme:payment"), "create", "deployments", "search-dev", false},
		{"an owner mapping lets maintainers write where payment owns", team("acme:payment-maintainers"), "create", "deployments", "payment-dev", true},
		{"developers cannot read Secrets", team("acme:search"), "get", "secrets", "search-dev", false},
		{"developers cannot write RoleBindings", team("acme:payment"), "create", "rolebindings", "payment-dev", false},
		{"developers cannot exec into pods", team("acme:payment"), "create", "pods/exec", "payment-dev", false},
		{"a user bound by namespace reads there", user("alice"), "list", "pods", "observability", true},
		{"a viewer cannot write", user("alice"), "create", "deployments", "observability", false},
		{"owned scope never binds a user", user("alice"), "list", "pods", "payment-dev", false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := can(r.who, r.verb, r.resource, r.namespace); got != r.want {
				t.Errorf("can-i %s %s -n %s %v = %v, want %v", r.verb, r.resource, r.namespace, r.who, got, r.want)
			}
		})
	}
}
