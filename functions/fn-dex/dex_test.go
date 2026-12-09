package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	gotemplate "text/template"

	"github.com/Masterminds/sprig/v3"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

var dex = Connection{Name: "dex", Issuer: "https://dex.example.com", Namespace: "wxops-platform", Store: "vault-platform", Prefix: "dex"}

// A value that breaks any record built by string concatenation.
const nasty = `a"b\c{{ .x }}`

func byKey(rs []Resource) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range rs {
		out[r.Key] = r.Obj
	}
	return out
}

func get(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		v = v.(map[string]any)[p]
	}
	return v
}

// render does what External Secrets Operator does with a PushSecret: renders its record template over the source Secret's keys with sprig.
func render(t *testing.T, push map[string]any, secret map[string]string) map[string]any {
	t.Helper()
	tmpl := get(push, "spec", "template", "data", "record").(string)
	var b bytes.Buffer
	if err := gotemplate.Must(gotemplate.New("r").Funcs(sprig.TxtFuncMap()).Parse(tmpl)).Execute(&b, secret); err != nil {
		t.Fatalf("template does not render: %v\n%s", err, tmpl)
	}
	var record map[string]any
	if err := json.Unmarshal(b.Bytes(), &record); err != nil {
		t.Fatalf("record is not JSON: %v\n%s", err, b.String())
	}
	return record
}

// list reads a list the record carries as a JSON-encoded string — the store cannot hold a nested list, and the chart decodes it.
func list(t *testing.T, v any) []any {
	t.Helper()
	var out []any
	if err := json.Unmarshal([]byte(v.(string)), &out); err != nil {
		t.Fatalf("%v is not a JSON-encoded list", v)
	}
	return out
}

func client(mut func(*v1alpha1.XDexClientSpec)) v1alpha1.XDexClientSpec {
	s := v1alpha1.XDexClientSpec{ClientID: ptr("grafana"), RedirectURIs: &[]string{"https://grafana.example.com/login/generic_oauth"}}
	if mut != nil {
		mut(&s)
	}
	return s
}

func TestAClientSecretIsGeneratedOnceAndOnlyESOEverSeesIt(t *testing.T) {
	r := byKey(Client("grafana", client(nil), dex).Resources)
	gen := r["generated"]
	if get(gen, "spec", "refreshPolicy") != "CreatedOnce" || get(gen, "metadata", "name") != "client-grafana-1" {
		t.Errorf("generated = %v; want a CreatedOnce ExternalSecret client-grafana-1", gen)
	}
	if get(r["record"], "spec", "selector", "secret", "name") != "client-grafana-1" || get(r["record"], "metadata", "namespace") != "wxops-platform" {
		t.Error("want the record pushed from the generated Secret, in Dex's namespace")
	}
	rec := render(t, r["record"], map[string]string{"client-secret": nasty})
	if rec["id"] != "grafana" || rec["secret"] != nasty || list(t, rec["redirectURIs"])[0] != "https://grafana.example.com/login/generic_oauth" {
		t.Errorf("record = %v; want id, the secret exactly, redirectURIs", rec)
	}
}

func TestBumpingTheGenerationGeneratesANewClientSecret(t *testing.T) {
	r := byKey(Client("grafana", client(func(s *v1alpha1.XDexClientSpec) {
		s.Secret = &v1alpha1.XDexClientSpecSecret{Generation: ptr(2)}
	}), dex).Resources)
	if get(r["generated"], "metadata", "name") != "client-grafana-2" || get(r["record"], "spec", "selector", "secret", "name") != "client-grafana-2" {
		t.Error("want generation 2 to be a new Secret, and the record to follow it")
	}
}

func TestAPublicClientHasNoSecret(t *testing.T) {
	r := byKey(Client("cli", client(func(s *v1alpha1.XDexClientSpec) { s.Public = ptr(true) }), dex).Resources)
	if _, ok := r["generator"]; ok {
		t.Error("want nothing generated for a public client")
	}
	rec := render(t, r["record"], map[string]string{"client-id": "grafana"})
	if rec["public"] != true || rec["secret"] != nil {
		t.Errorf("record = %v; want public, no secret", rec)
	}
}

func TestAnExistingClientSecretIsPushedFromItsOwnNamespace(t *testing.T) {
	r := byKey(Client("grafana", client(func(s *v1alpha1.XDexClientSpec) {
		s.Secret = &v1alpha1.XDexClientSpecSecret{Source: ptr(v1alpha1.XDexClientSpecSecretSourceSecretRef),
			SecretRef: &v1alpha1.XDexClientSpecSecretSecretRef{Namespace: ptr("monitoring"), Name: ptr("grafana-oidc"), Key: ptr("secret")}}
	}), dex).Resources)
	push := r["record"]
	if get(push, "metadata", "namespace") != "monitoring" || get(push, "spec", "selector", "secret", "name") != "grafana-oidc" {
		t.Errorf("push = %v; want it beside the Secret it reads", push["metadata"])
	}
	if _, ok := r["generated"]; ok {
		t.Error("want nothing generated")
	}
	if rec := render(t, push, map[string]string{"secret": nasty}); rec["secret"] != nasty {
		t.Errorf("secret = %v; want the Secret's key 'secret'", rec["secret"])
	}
}

func TestDeliverToKeepsTheCredentialInTheApplicationsNamespace(t *testing.T) {
	res := Client("grafana", client(func(s *v1alpha1.XDexClientSpec) {
		s.DeliverTo = &v1alpha1.XDexClientSpecDeliverTo{Namespace: ptr("monitoring"), Name: ptr("grafana-oidc")}
	}), dex)
	d := byKey(res.Resources)["deliver"]
	if get(d, "metadata", "namespace") != "monitoring" || res.SecretRef.Name != "grafana-oidc" {
		t.Fatalf("deliver = %v; want an ExternalSecret in monitoring, reported as the client's Secret", d["metadata"])
	}
	data := get(d, "spec", "data").([]any)
	if len(data) != 2 || get(data[1].(map[string]any), "remoteRef", "key") != "dex/clients/grafana" {
		t.Errorf("data = %v; want client-id and client-secret read back from dex/clients/grafana", data)
	}
	if get(d, "spec", "target", "template", "data", "issuer") != "https://dex.example.com" {
		t.Error("want the issuer delivered too")
	}
}

func TestAPinnipedSupervisorGetsItsCredentialInPinnipedsShape(t *testing.T) {
	res := Client("pinniped-supervisor", client(func(s *v1alpha1.XDexClientSpec) {
		f := v1alpha1.XDexClientSpecDeliverToFormatPinniped
		s.DeliverTo = &v1alpha1.XDexClientSpecDeliverTo{Namespace: ptr("pinniped-supervisor"), Name: ptr("dex-client"), Format: &f}
	}), dex)
	tmpl := get(byKey(res.Resources)["deliver"], "spec", "target", "template").(map[string]any)
	keys := tmpl["data"].(map[string]any)
	if tmpl["type"] != "secrets.pinniped.dev/oidc-client" || keys["clientID"] == nil || keys["clientSecret"] == nil || len(keys) != 2 {
		t.Errorf("template = %v; want type secrets.pinniped.dev/oidc-client with clientID and clientSecret only", tmpl)
	}
}

func TestALiteralDoubleBraceStaysLiteral(t *testing.T) {
	r := byKey(Client("grafana", client(func(s *v1alpha1.XDexClientSpec) { s.DisplayName = ptr("{{ .client-secret }}") }), dex).Resources)
	if rec := render(t, r["record"], map[string]string{"client-secret": "s3cret"}); rec["name"] != "{{ .client-secret }}" {
		t.Errorf("name = %v; want the display name as written, never a template", rec["name"])
	}
}

func user(mut func(*v1alpha1.XDexStaticPasswordSpec)) v1alpha1.XDexStaticPasswordSpec {
	s := v1alpha1.XDexStaticPasswordSpec{Email: ptr("admin@example.com"), Username: ptr("admin"), Groups: &[]string{"platform:admins"}}
	if mut != nil {
		mut(&s)
	}
	return s
}

func TestAGeneratedPasswordIsHashedOnce(t *testing.T) {
	res := StaticPassword("admin", user(nil), dex)
	r := byKey(res.Resources)
	gen := r["generated"]
	if get(gen, "spec", "refreshPolicy") != "CreatedOnce" || !strings.Contains(get(gen, "spec", "target", "template", "data", "hash").(string), "bcrypt") {
		t.Errorf("generated = %v; want the bcrypt hash made once, beside the password", gen["spec"])
	}
	rec := render(t, r["record"], map[string]string{"hash": "$2a$10$abc"})
	if rec["email"] != "admin@example.com" || rec["userID"] != "admin" || rec["hash"] != "$2a$10$abc" || list(t, rec["groups"])[0] != "platform:admins" {
		t.Errorf("record = %v; want email, userID defaulting to username, the hash, groups", rec)
	}
	if res.RecordKey != "dex/users/admin" || res.SecretRef.Name != "user-admin-1" {
		t.Errorf("recordKey %s, secretRef %v", res.RecordKey, res.SecretRef)
	}
}

func TestAUserFromAnExistingHashGeneratesNothing(t *testing.T) {
	r := byKey(StaticPassword("admin", user(func(s *v1alpha1.XDexStaticPasswordSpec) {
		s.Password = &v1alpha1.XDexStaticPasswordSpecPassword{Source: ptr(v1alpha1.XDexStaticPasswordSpecPasswordSourceSecretRef),
			SecretRef: &v1alpha1.XDexStaticPasswordSpecPasswordSecretRef{Namespace: ptr("ops"), Name: ptr("break-glass")}}
		s.Groups = nil
	}), dex).Resources)
	if _, ok := r["generated"]; ok || get(r["record"], "metadata", "namespace") != "ops" {
		t.Error("want only the record, pushed from the Secret's namespace")
	}
	if rec := render(t, r["record"], map[string]string{"hash": "$2a$10$abc"}); rec["groups"] != nil {
		t.Errorf("record = %v; want no groups key when there are none", rec)
	}
}

func scm(vendor, baseURL string) Scm {
	return Scm{Name: "gitea", Vendor: vendor, BaseURL: baseURL, OAuth: &SecretRef{Namespace: "scm", Name: "gitea-oauth"},
		Orgs: []ScmOrg{{Name: "acme", Teams: []string{"owners", "payment"}}, {Name: "empty"}}}
}

func connectorConfig(t *testing.T, r ConnectorResult) (map[string]any, map[string]any) {
	t.Helper()
	rec := render(t, r.Resources[0].Obj, map[string]string{"client-id": "id" + nasty, "client-secret": nasty})
	var cfg map[string]any
	if err := json.Unmarshal([]byte(rec["config"].(string)), &cfg); err != nil {
		t.Fatalf("config is not a JSON-encoded object: %v", rec["config"])
	}
	return rec, cfg
}

func TestAConnectorLetsOnlyTheDiscoveredTeamsIn(t *testing.T) {
	r := Connector("gitea", v1alpha1.XDexConnectorSpec{ConnectorID: ptr("gitea")}, dex, scm("gitea", "https://gitea.example.com"))
	rec, cfg := connectorConfig(t, r)
	if rec["type"] != "gitea" || rec["id"] != "gitea" || r.RecordKey != "dex/connectors/gitea" || r.TeamCount != 2 {
		t.Errorf("record = %v, key %s, teams %d", rec, r.RecordKey, r.TeamCount)
	}
	orgs := cfg["orgs"].([]any)
	if len(orgs) != 1 || orgs[0].(map[string]any)["name"] != "acme" || len(orgs[0].(map[string]any)["teams"].([]any)) != 2 {
		t.Errorf("orgs = %v; want acme with its two teams, and no org without teams — Dex would let all its members in", orgs)
	}
	if cfg["clientSecret"] != nasty || cfg["clientID"] != "id"+nasty || cfg["redirectURI"] != "https://dex.example.com/callback" || cfg["baseURL"] != "https://gitea.example.com" {
		t.Errorf("config = %v; want the OAuth app's id and secret exactly, Dex's callback, the Gitea URL", cfg)
	}
	push := r.Resources[0].Obj
	if get(push, "metadata", "namespace") != "scm" || get(push, "spec", "selector", "secret", "name") != "gitea-oauth" {
		t.Error("want the record pushed from the OAuth app's Secret, in its namespace")
	}
}

func TestAGitHubConnectorUsesTeamSlugsAndNamesEnterpriseByHost(t *testing.T) {
	_, cfg := connectorConfig(t, Connector("gh", v1alpha1.XDexConnectorSpec{ConnectorID: ptr("github")}, dex, scm("github", "")))
	if cfg["teamNameField"] != "slug" || cfg["hostName"] != nil || cfg["baseURL"] != nil {
		t.Errorf("config = %v; want slugs, and no host for github.com", cfg)
	}
	_, cfg = connectorConfig(t, Connector("ghe", v1alpha1.XDexConnectorSpec{ConnectorID: ptr("ghe")}, dex, scm("github", "https://ghe.example.com/api/v3")))
	if cfg["hostName"] != "ghe.example.com" {
		t.Errorf("hostName = %v; want ghe.example.com", cfg["hostName"])
	}
}

func TestAConnectorThatWouldAdmitNobodyComposesNothing(t *testing.T) {
	s := scm("gitea", "https://gitea.example.com")
	s.Orgs = []ScmOrg{{Name: "acme"}}
	if r := Connector("gitea", v1alpha1.XDexConnectorSpec{ConnectorID: ptr("gitea")}, dex, s); len(r.Resources) != 0 || !strings.Contains(r.Reason, "no teams") {
		t.Errorf("got %d resources, reason %q; want none, saying no teams", len(r.Resources), r.Reason)
	}
	s = scm("gitea", "https://gitea.example.com")
	s.OAuth = nil
	if r := Connector("gitea", v1alpha1.XDexConnectorSpec{ConnectorID: ptr("gitea")}, dex, s); len(r.Resources) != 0 || !strings.Contains(r.Reason, "oauth") {
		t.Errorf("got %d resources, reason %q; want none, saying there is no OAuth app", len(r.Resources), r.Reason)
	}
}

func TestAConnectionFillsInTheChartsDefaults(t *testing.T) {
	c := ConnectionFrom(map[string]any{"metadata": map[string]any{"name": "dex"}, "spec": map[string]any{"issuer": "https://dex.example.com/"}})
	if c.Namespace != "wxops-platform" || c.ConfigExternalSecret != "dex-config" || c.Store != "vault-platform" || c.Prefix != "dex" || c.CallbackURL() != "https://dex.example.com/callback" {
		t.Errorf("connection = %+v", c)
	}
}

func ptr[T any](v T) *T { return &v }
