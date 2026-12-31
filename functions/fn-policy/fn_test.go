package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const personaSRE = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPersona","metadata":{"name":"sre"},
  "spec":{"description":"d","members":{"teams":["acme:sre"]}}}`

func newRequest(xr string, observed ...string) *fnv1.RunFunctionRequest {
	req := &fnv1.RunFunctionRequest{
		Observed:          &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:           &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
		RequiredResources: map[string]*fnv1.Resources{personasKey: {Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(personaSRE)}}}},
	}
	for _, name := range observed {
		req.Observed.Resources[name] = &fnv1.Resource{Resource: resource.MustStructJSON(`{"apiVersion":"v1","kind":"X","metadata":{"name":"x"}}`)}
	}
	return req
}

func run(t *testing.T, req *fnv1.RunFunctionRequest) *fnv1.RunFunctionResponse {
	t.Helper()
	f := &Function{log: logging.NewNopLogger(), now: func() time.Time { return now }}
	rsp, err := f.RunFunction(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rsp.GetResults() {
		if r.GetSeverity() == fnv1.Severity_SEVERITY_FATAL {
			t.Fatalf("fatal result: %s", r.GetMessage())
		}
	}
	return rsp
}

func status(rsp *fnv1.RunFunctionResponse) map[string]any {
	return rsp.GetDesired().GetComposite().GetResource().AsMap()["status"].(map[string]any)
}

const secretGuard = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPolicy","metadata":{"name":"secrets"},
  "spec":{"template":"secret-guard","mode":"Deny","scmOrgs":["acme"],"exemptPersonaRef":{"name":"sre"}}}`

func TestAsksCrossplaneForEveryXPersona(t *testing.T) {
	sel := run(t, newRequest(secretGuard)).GetRequirements().GetResources()[personasKey]
	if sel.GetKind() != "XPersona" || sel.GetApiVersion() != "wxops.cloud/v1alpha1" || len(sel.GetMatchLabels().GetLabels()) != 0 {
		t.Errorf("requirement = %v; want every wxops.cloud XPersona", sel)
	}
}

func TestComposesThePolicyAndItsBindingReadyOnceTheyExist(t *testing.T) {
	rsp := run(t, newRequest(secretGuard))
	for _, key := range []string{"policy", "binding"} {
		if d, ok := rsp.GetDesired().GetResources()[key]; !ok || d.GetReady() != fnv1.Ready_READY_FALSE {
			t.Errorf("%s: want desired and not yet ready", key)
		}
	}
	if s := status(rsp); s["ready"] != false || s["policyName"] != "wxops-secrets" {
		t.Errorf("status = %v; want not ready, policy wxops-secrets", s)
	}
	rsp = run(t, newRequest(secretGuard, "policy", "binding"))
	if s := status(rsp); s["ready"] != true || s["synced"] != true {
		t.Errorf("status = %v; want ready and synced once both exist", s)
	}
}

func TestATemporaryExemptionRendersAgainWhenItEnds(t *testing.T) {
	xr := `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPolicy","metadata":{"name":"secrets"},
	  "spec":{"template":"secret-guard","scmOrgs":["acme"],"temporaryExemptPersonaRef":{"name":"sre","until":"` + now.Add(20*time.Second).Format(time.RFC3339) + `"}}}`
	rsp := run(t, newRequest(xr))
	if ttl := rsp.GetMeta().GetTtl().AsDuration(); ttl != 20*time.Second {
		t.Errorf("ttl = %s; want 20s, the time left on the exemption", ttl)
	}
	if status(rsp)["exemptUntil"] == nil {
		t.Error("want status.exemptUntil while the exemption lasts")
	}
}

func TestAPersonaWhoseBindingsFailStillExemptsItsMembers(t *testing.T) {
	// Crossplane writes no status while a binding cannot be applied, such as one in a namespace that does not exist.
	req := newRequest(secretGuard, "policy", "binding")
	req.RequiredResources[personasKey].Items[0].Resource = resource.MustStructJSON(`{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPersona",
	  "metadata":{"name":"sre"},"spec":{"description":"d","members":{"teams":["acme:sre"],"groups":["oncall","acme:sre"],"users":["paula"]}}}`)
	rsp := run(t, req)
	policy := rsp.GetDesired().GetResources()["policy"].GetResource().String()
	if !strings.Contains(policy, "g in ['acme:sre', 'oncall']") || !strings.Contains(policy, "username in ['paula']") {
		t.Errorf("policy = %s; want the persona's teams, groups and users exempt", policy)
	}
	if s := status(rsp); s["ready"] != true || s["synced"] != true {
		t.Errorf("status = %v; want ready and synced", s)
	}
}
