package main

import (
	"fmt"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// ClientResult is what an XDexClient composes, and where its credential is.
type ClientResult struct {
	Resources []Resource
	RecordKey string
	SecretRef SecretRef
}

// Client composes an XDexClient: its secret (generated once, or an existing Secret), the record in the store, and optionally the credential
// delivered to the application's namespace.
func Client(name string, spec v1alpha1.XDexClientSpec, c Connection) ClientResult {
	id := *spec.ClientID
	recordKey := c.Prefix + "/clients/" + id
	public := spec.Public != nil && *spec.Public
	base := trim253("client-" + name)

	record := map[string]any{"id": id, "name": deref(spec.DisplayName, id), "redirectURIs": encode(*spec.RedirectURIs)}
	var out []Resource
	var src SecretRef
	switch {
	case public:
		// Nothing secret: a plain Secret holding the id is the PushSecret's source.
		record["public"] = true
		src = SecretRef{Namespace: c.Namespace, Name: base + "-public", Key: "client-id"}
		out = append(out, Resource{Key: "public", Obj: map[string]any{
			"apiVersion": "v1", "kind": "Secret",
			"metadata":   map[string]any{"name": src.Name, "namespace": src.Namespace},
			"stringData": map[string]any{"client-id": id},
		}})
	case spec.Secret != nil && spec.Secret.Source != nil && *spec.Secret.Source == v1alpha1.XDexClientSpecSecretSourceSecretRef:
		r := spec.Secret.SecretRef
		src = SecretRef{Namespace: *r.Namespace, Name: *r.Name, Key: deref(r.Key, "client-secret")}
		record["secret"] = placeholder(src.Key)
	default:
		gen := 1
		if spec.Secret != nil && spec.Secret.Generation != nil {
			gen = *spec.Secret.Generation
		}
		src = SecretRef{Namespace: c.Namespace, Name: trim253(fmt.Sprintf("%s-%d", base, gen)), Key: "client-secret"}
		record["secret"] = placeholder(src.Key)
		out = append(out, passwordGenerator(c.Namespace, base),
			generatedOnce(src.Namespace, src.Name, base, map[string]string{"client-id": id, "client-secret": "{{ .password }}"}))
	}
	pushName := base
	if src.Namespace != c.Namespace {
		pushName = trim253("dex-" + base)
	}
	out = append(out, pushRecord(c, src.Namespace, pushName, src.Name, recordKey, template(encode(record), src.Key)))

	result := ClientResult{RecordKey: recordKey, SecretRef: SecretRef{Namespace: src.Namespace, Name: src.Name}}
	if d := spec.DeliverTo; d != nil {
		result.SecretRef = SecretRef{Namespace: *d.Namespace, Name: *d.Name}
		pinniped := d.Format != nil && *d.Format == v1alpha1.XDexClientSpecDeliverToFormatPinniped
		out = append(out, deliver(c, *d.Namespace, *d.Name, recordKey, public, pinniped))
	}
	result.Resources = out
	return result
}

// deliver keeps the client's credential, read back from its record, in a Secret in the application's namespace — in Pinniped's shape when the
// application is a Pinniped Supervisor.
func deliver(c Connection, namespace, name, recordKey string, public, pinniped bool) Resource {
	data := []any{map[string]any{"secretKey": "client-id", "remoteRef": map[string]any{"key": recordKey, "property": "id"}}}
	tmpl := map[string]any{"client-id": "{{ index . \"client-id\" }}", "issuer": c.Issuer}
	if !public {
		data = append(data, map[string]any{"secretKey": "client-secret", "remoteRef": map[string]any{"key": recordKey, "property": "secret"}})
		tmpl["client-secret"] = "{{ index . \"client-secret\" }}"
	}
	template := map[string]any{"engineVersion": "v2", "data": tmpl}
	if pinniped {
		tmpl = map[string]any{"clientID": "{{ index . \"client-id\" }}"}
		if !public {
			tmpl["clientSecret"] = "{{ index . \"client-secret\" }}"
		}
		template = map[string]any{"engineVersion": "v2", "type": "secrets.pinniped.dev/oidc-client", "data": tmpl}
	}
	return Resource{Key: "deliver", Obj: map[string]any{
		"apiVersion": "external-secrets.io/v1",
		"kind":       "ExternalSecret",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec": map[string]any{
			"refreshInterval": "1m",
			"secretStoreRef":  map[string]any{"name": c.Store, "kind": "ClusterSecretStore"},
			"data":            data,
			"target":          map[string]any{"name": name, "creationPolicy": "Owner", "template": template},
		},
	}}
}

func deref[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}
