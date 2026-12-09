package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Connection is one Dex, as an XDexConnection describes it.
type Connection struct {
	Name                 string
	Issuer               string
	Namespace            string
	ConfigExternalSecret string
	Store                string
	Prefix               string
}

// ConnectionFrom reads an XDexConnection, with the API's defaults for anything unset.
func ConnectionFrom(obj map[string]any) Connection {
	meta, _ := obj["metadata"].(map[string]any)
	spec, _ := obj["spec"].(map[string]any)
	store, _ := spec["secretStoreRef"].(map[string]any)
	return Connection{
		Name:                 str(meta, "name", ""),
		Issuer:               strings.TrimSuffix(str(spec, "issuer", ""), "/"),
		Namespace:            str(spec, "namespace", "wxops-platform"),
		ConfigExternalSecret: str(spec, "configExternalSecret", "dex-config"),
		Store:                str(store, "name", "vault-platform"),
		Prefix:               str(spec, "prefix", "dex"),
	}
}

// CallbackURL is the redirect URI a Git host's OAuth app registers for Dex.
func (c Connection) CallbackURL() string { return c.Issuer + "/callback" }

// Resource is one composed resource, keyed by its composition resource name.
type Resource struct {
	Key string
	Obj map[string]any
}

// SecretRef points at a key of a Secret.
type SecretRef struct{ Namespace, Name, Key string }

// passwordGenerator is External Secrets Operator's Password generator: letters and digits only.
func passwordGenerator(namespace, name string) Resource {
	return Resource{Key: "generator", Obj: map[string]any{
		"apiVersion": "generators.external-secrets.io/v1alpha1",
		"kind":       "Password",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec":       map[string]any{"length": 32, "digits": 8, "symbols": 0, "noUpper": false, "allowRepeat": true},
	}}
}

// generatedOnce is a Secret External Secrets Operator fills from the generator once and never again; data templates the generated .password.
// A new generation is a new name, so a rotation is a new Secret.
func generatedOnce(namespace, name, generator string, data map[string]string) Resource {
	tmpl := map[string]any{}
	for k, v := range data {
		tmpl[k] = v
	}
	return Resource{Key: "generated", Obj: map[string]any{
		"apiVersion": "external-secrets.io/v1",
		"kind":       "ExternalSecret",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec": map[string]any{
			"refreshPolicy": "CreatedOnce",
			"dataFrom": []any{map[string]any{"sourceRef": map[string]any{"generatorRef": map[string]any{
				"apiVersion": "generators.external-secrets.io/v1alpha1", "kind": "Password", "name": generator,
			}}}},
			"target": map[string]any{"name": name, "creationPolicy": "Owner", "template": map[string]any{"engineVersion": "v2", "data": tmpl}},
		},
	}}
}

// pushRecord writes the record template, rendered from the source Secret's keys, to the store. Deleting it deletes the record.
func pushRecord(c Connection, namespace, name, source, recordKey, record string) Resource {
	return Resource{Key: "record", Obj: map[string]any{
		"apiVersion": "external-secrets.io/v1alpha1",
		"kind":       "PushSecret",
		"metadata":   map[string]any{"name": name, "namespace": namespace},
		"spec": map[string]any{
			"refreshInterval": "1m",
			"deletionPolicy":  "Delete",
			"updatePolicy":    "Replace",
			"secretStoreRefs": []any{map[string]any{"name": c.Store, "kind": "ClusterSecretStore"}},
			"selector":        map[string]any{"secret": map[string]any{"name": source}},
			"template":        map[string]any{"engineVersion": "v2", "data": map[string]any{"record": record}},
			"data":            []any{map[string]any{"match": map[string]any{"secretKey": "record", "remoteRef": map[string]any{"remoteKey": recordKey}}}},
		},
	}}
}

// The record templates. Literal values are JSON-encoded here; secret values are only ever template expressions ESO fills in, so the function
// never sees them. A placeholder "@@key@@" stands for the source Secret's key until the JSON is final.

func placeholder(key string) string { return "@@" + key + "@@" }

// encode is JSON without HTML escaping, so URLs stay readable in the record.
func encode(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// template turns final record JSON into an ESO template: literal "{{" is escaped, and each placeholder becomes the Secret value it names,
// JSON-encoded once at the top level, or twice inside a JSON-encoded string (a connector's config).
func template(recordJSON string, keys ...string) string {
	t := strings.ReplaceAll(recordJSON, "{{", `{{"{{"}}`)
	for _, k := range keys {
		t = strings.ReplaceAll(t, `\"`+placeholder(k)+`\"`, fmt.Sprintf(`{{ index . %q | toJson | toJson | trimPrefix "\"" | trimSuffix "\"" }}`, k))
		t = strings.ReplaceAll(t, `"`+placeholder(k)+`"`, fmt.Sprintf(`{{ index . %q | toJson }}`, k))
	}
	return t
}

func str(m map[string]any, k, def string) string {
	if s, ok := m[k].(string); ok && s != "" {
		return s
	}
	return def
}

// trim253 keeps a name within Kubernetes' 253 characters.
func trim253(s string) string {
	if len(s) > 253 {
		return strings.TrimRight(s[:253], "-.")
	}
	return s
}
