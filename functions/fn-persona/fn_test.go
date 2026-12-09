package main

import (
	"context"
	"testing"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const xr = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPersona","metadata":{"name":"devs"},
  "spec":{"description":"d","members":{"teams":["acme:payment"]},"bindings":[{"role":"wxops:persona-developers","scope":"owned"}]}}`

const tenantNS = `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"payment-dev","labels":{"wxops.cloud/owner":"payment","wxops.cloud/tenant-namespace":"true"}}}`

func newRequest(observedBinding bool) *fnv1.RunFunctionRequest {
	req := &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:  &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
		RequiredResources: map[string]*fnv1.Resources{
			namespacesKey: {Items: []*fnv1.Resource{{Resource: resource.MustStructJSON(tenantNS)}}},
		},
	}
	if observedBinding {
		req.Observed.Resources["rolebinding-payment-dev-persona-developers"] = &fnv1.Resource{Resource: resource.MustStructJSON(
			`{"apiVersion":"rbac.authorization.k8s.io/v1","kind":"RoleBinding","metadata":{"name":"wxops-devs-persona-developers","namespace":"payment-dev"}}`)}
	}
	return req
}

func run(t *testing.T, req *fnv1.RunFunctionRequest) *fnv1.RunFunctionResponse {
	t.Helper()
	rsp, err := (&Function{log: logging.NewNopLogger()}).RunFunction(context.Background(), req)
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

func TestAsksCrossplaneForTheTenantNamespaces(t *testing.T) {
	sel := run(t, newRequest(false)).GetRequirements().GetResources()[namespacesKey]
	if sel.GetKind() != "Namespace" || sel.GetMatchLabels().GetLabels()[tenantLabel] != "true" {
		t.Errorf("requirement = %v; want Namespaces labelled %s=true", sel, tenantLabel)
	}
}

func TestABindingNotYetCreatedIsDesiredButThePersonaIsNotReady(t *testing.T) {
	rsp := run(t, newRequest(false))
	d, ok := rsp.GetDesired().GetResources()["rolebinding-payment-dev-persona-developers"]
	if !ok {
		t.Fatal("want the RoleBinding for payment-dev to be desired")
	}
	if d.GetReady() != fnv1.Ready_READY_FALSE {
		t.Errorf("binding ready = %v; want READY_FALSE until it exists", d.GetReady())
	}
	if s := status(rsp); s["ready"] != false || s["created"] != false {
		t.Errorf("status = %v; want created and ready false", s)
	}
}

func TestOnceEveryBindingExistsThePersonaIsCreatedAndReady(t *testing.T) {
	rsp := run(t, newRequest(true))
	if r := rsp.GetDesired().GetResources()["rolebinding-payment-dev-persona-developers"].GetReady(); r != fnv1.Ready_READY_TRUE {
		t.Errorf("binding ready = %v; want READY_TRUE", r)
	}
	s := status(rsp)
	if s["ready"] != true || s["created"] != true || s["synced"] != true {
		t.Errorf("status = %v; want created, ready and synced", s)
	}
	if s["subjectCount"] != float64(1) || s["bindingCount"] != float64(1) {
		t.Errorf("counts = %v/%v; want 1/1", s["subjectCount"], s["bindingCount"])
	}
}
