package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"
)

const connectionXR = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XDexConnection","metadata":{"name":"dex"},
  "spec":{"issuer":"https://dex.example.com","namespace":"wxops-platform","configExternalSecret":"dex-config","secretStoreRef":{"name":"vault-platform"},"prefix":"dex"}}`

const clientXR = `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XDexClient","metadata":{"name":"grafana"},
  "spec":{"connectionRef":{"name":"dex"},"clientID":"grafana","redirectURIs":["https://grafana.example.com/cb"],"secret":{"source":"generate","generation":1}}}`

func esoObject(kind, name, ready, message string) string {
	return `{"apiVersion":"external-secrets.io/v1","kind":"` + kind + `","metadata":{"name":"` + name + `","namespace":"wxops-platform"},
	  "status":{"conditions":[{"type":"Ready","status":"` + ready + `","message":"` + message + `"}]}}`
}

func newRequest(xr string, required map[string][]string, observed map[string]string) *fnv1.RunFunctionRequest {
	req := &fnv1.RunFunctionRequest{
		Observed: &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}, Resources: map[string]*fnv1.Resource{}},
		Desired:  &fnv1.State{Composite: &fnv1.Resource{Resource: resource.MustStructJSON(xr)}},
	}
	if required != nil {
		req.RequiredResources = map[string]*fnv1.Resources{}
		for k, items := range required {
			rs := &fnv1.Resources{}
			for _, i := range items {
				rs.Items = append(rs.Items, &fnv1.Resource{Resource: resource.MustStructJSON(i)})
			}
			req.RequiredResources[k] = rs
		}
	}
	for k, o := range observed {
		req.Observed.Resources[k] = &fnv1.Resource{Resource: resource.MustStructJSON(o)}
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
	s, _ := rsp.GetDesired().GetComposite().GetResource().AsMap()["status"].(map[string]any)
	return s
}

func TestNothingIsComposedBeforeTheReferencesAreFetched(t *testing.T) {
	rsp := run(t, newRequest(clientXR, nil, nil))
	if len(rsp.GetDesired().GetResources()) != 0 || status(rsp) != nil {
		t.Error("want nothing composed and no status before Crossplane fetches the XDexConnection")
	}
	if sel := rsp.GetRequirements().GetResources()[connectionKey]; sel.GetKind() != "XDexConnection" || sel.GetMatchName() != "dex" {
		t.Errorf("requirement = %v; want the XDexConnection dex", sel)
	}
}

func TestAConnectionIsReadyWhenDexsConfigRenders(t *testing.T) {
	rsp := run(t, newRequest(connectionXR, map[string][]string{configKey: {esoObject("ExternalSecret", "dex-config", "True", "")}}, nil))
	if s := status(rsp); s["ready"] != true || s["callbackURL"] != "https://dex.example.com/callback" {
		t.Errorf("status = %v; want ready with the callback URL", s)
	}
	if sel := rsp.GetRequirements().GetResources()[configKey]; sel.GetNamespace() != "wxops-platform" || sel.GetMatchName() != "dex-config" {
		t.Errorf("requirement = %v; want ExternalSecret wxops-platform/dex-config", sel)
	}
}

func TestAConnectionWithoutTheChartSaysSo(t *testing.T) {
	s := status(run(t, newRequest(connectionXR, map[string][]string{configKey: {}}, nil)))
	if s["ready"] != false || !strings.Contains(s["syncMessage"].(string), "dexidp chart") {
		t.Errorf("status = %v; want not ready, pointing at the chart", s)
	}
}

func TestAClientIsReadyOnceItsRecordIsPushed(t *testing.T) {
	rsp := run(t, newRequest(clientXR, map[string][]string{connectionKey: {connectionXR}}, map[string]string{
		"generator": `{"apiVersion":"generators.external-secrets.io/v1alpha1","kind":"Password","metadata":{"name":"client-grafana"}}`,
		"generated": esoObject("ExternalSecret", "client-grafana-1", "True", ""),
		"record":    esoObject("PushSecret", "client-grafana", "True", ""),
	}))
	s := status(rsp)
	if s["ready"] != true || s["recordKey"] != "dex/clients/grafana" {
		t.Errorf("status = %v; want ready, recordKey dex/clients/grafana", s)
	}
	if len(rsp.GetDesired().GetResources()) != 3 {
		t.Errorf("got %d resources; want generator, generated Secret, record", len(rsp.GetDesired().GetResources()))
	}
}

func TestAFailedPushIsNotReadyAndSaysWhy(t *testing.T) {
	s := status(run(t, newRequest(clientXR, map[string][]string{connectionKey: {connectionXR}}, map[string]string{
		"generator": `{"apiVersion":"generators.external-secrets.io/v1alpha1","kind":"Password","metadata":{"name":"client-grafana"}}`,
		"generated": esoObject("ExternalSecret", "client-grafana-1", "True", ""),
		"record":    esoObject("PushSecret", "client-grafana", "False", "permission denied"),
	})))
	if s["ready"] != false || s["synced"] != false || s["syncMessage"] != "PushSecret client-grafana: permission denied" {
		t.Errorf("status = %v; want not ready, not synced, the store's error", s)
	}
}

func TestAConnectionWhoseIssuerIsNotDexsSaysSo(t *testing.T) {
	// The chart's config ExternalSecret carries Dex's settings as JSON inside its template.
	es, _ := json.Marshal(map[string]any{
		"apiVersion": "external-secrets.io/v1", "kind": "ExternalSecret",
		"metadata": map[string]any{"name": "dex-config", "namespace": "wxops-platform"},
		"spec": map[string]any{"target": map[string]any{"template": map[string]any{"data": map[string]any{
			"config.yaml": "{{- $cfg := fromJson `{\"issuer\":\"http://dex.other.example\",\"web\":{}}` -}}",
		}}}},
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
	})
	s := status(run(t, newRequest(connectionXR, map[string][]string{configKey: {string(es)}}, nil)))
	if s["ready"] != false || !strings.Contains(fmt.Sprint(s["syncMessage"]), "Dex's issuer is http://dex.other.example") {
		t.Errorf("status = %v; want not ready, naming Dex's own issuer", s)
	}
}
