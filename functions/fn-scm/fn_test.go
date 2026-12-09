package main

import (
	"context"
	"testing"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const xr = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XScmConnection","metadata":{"name":"gitea"},
  "spec":{"vendor":"gitea","baseURL":"http://gitea.example:3000","credentials":{"secretRef":{"namespace":"scm","name":"gitea-token","key":"token"}},
  "discovery":{"orgs":["acme"],"maxTeams":100},"oauth":{"secretRef":{"namespace":"scm","name":"gitea-oauth"}}}}`

func workspace(conditions, outputs string) string {
	return `{"apiVersion":"opentofu.upbound.io/v1beta1","kind":"Workspace","metadata":{"name":"gitea-acme"},
	  "status":{"conditions":` + conditions + `,"atProvider":{"outputs":` + outputs + `}}}`
}

func newRequest(observedWorkspace string) *fnv1.RunFunctionRequest {
	req := &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:  &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
	}
	if observedWorkspace != "" {
		req.Observed.Resources["discovery-acme"] = &fnv1.Resource{Resource: resource.MustStructJSON(observedWorkspace)}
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

func TestAWorkspaceNotYetCreatedIsDesiredAndTheConnectionIsNotReady(t *testing.T) {
	rsp := run(t, newRequest(""))
	if d, ok := rsp.GetDesired().GetResources()["discovery-acme"]; !ok || d.GetReady() != fnv1.Ready_READY_FALSE {
		t.Fatal("want the acme Workspace desired, not ready")
	}
	if s := status(rsp); s["ready"] != false || len(s["orgs"].([]any)) != 0 {
		t.Errorf("status = %v; want not ready, no orgs yet", s)
	}
}

func TestOnceTheWorkspaceHasReadTheTeamsTheyAreInStatus(t *testing.T) {
	rsp := run(t, newRequest(workspace(`[{"type":"Ready","status":"True"},{"type":"Synced","status":"True"}]`,
		`{"team_count":2,"teams":["owners","payment"]}`)))
	s := status(rsp)
	if s["ready"] != true || s["teamCount"] != float64(2) {
		t.Fatalf("status = %v; want ready with 2 teams", s)
	}
	teams := s["orgs"].([]any)[0].(map[string]any)["teams"].([]any)
	if g := teams[1].(map[string]any)["group"]; g != "acme:payment" {
		t.Errorf("group = %v; want acme:payment", g)
	}
	if ref := s["oauthSecretRef"].(map[string]any); ref["name"] != "gitea-oauth" {
		t.Errorf("oauthSecretRef = %v; want the OAuth Secret passed through by reference", ref)
	}
}

func TestAFailedReadIsNotReadyAndSaysWhy(t *testing.T) {
	rsp := run(t, newRequest(workspace(`[{"type":"Ready","status":"True"},{"type":"Synced","status":"False","message":"401 Unauthorized"}]`,
		`{"team_count":2,"teams":["owners","payment"]}`)))
	s := status(rsp)
	if s["ready"] != false || s["synced"] != false || s["syncMessage"] != "acme: 401 Unauthorized" {
		t.Errorf("status = %v; want not ready, not synced, the provider's message", s)
	}
}
