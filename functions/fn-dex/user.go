package main

import (
	"fmt"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// UserResult is what an XDexStaticPassword composes, and where its password or hash is.
type UserResult struct {
	Resources []Resource
	RecordKey string
	SecretRef SecretRef
}

// StaticPassword composes an XDexStaticPassword: a password generated once and hashed once (a new hash on every render would restart Dex
// every time), or an existing Secret's bcrypt hash, and the user's record in the store.
func StaticPassword(name string, spec v1alpha1.XDexStaticPasswordSpec, c Connection) UserResult {
	username := *spec.Username
	recordKey := c.Prefix + "/users/" + username
	base := trim253("user-" + name)

	record := map[string]any{"email": *spec.Email, "username": username, "userID": deref(spec.UserID, username)}
	if spec.Groups != nil && len(*spec.Groups) > 0 {
		record["groups"] = encode(*spec.Groups)
	}
	var out []Resource
	var src SecretRef
	p := spec.Password
	if p != nil && p.Source != nil && *p.Source == v1alpha1.XDexStaticPasswordSpecPasswordSourceSecretRef {
		src = SecretRef{Namespace: *p.SecretRef.Namespace, Name: *p.SecretRef.Name, Key: deref(p.SecretRef.Key, "hash")}
	} else {
		gen := 1
		if p != nil && p.Generation != nil {
			gen = *p.Generation
		}
		src = SecretRef{Namespace: c.Namespace, Name: trim253(fmt.Sprintf("%s-%d", base, gen)), Key: "hash"}
		out = append(out, passwordGenerator(c.Namespace, base),
			generatedOnce(src.Namespace, src.Name, base, map[string]string{"password": "{{ .password }}", "hash": "{{ .password | bcrypt }}"}))
	}
	record["hash"] = placeholder(src.Key)
	pushName := base
	if src.Namespace != c.Namespace {
		pushName = trim253("dex-" + base)
	}
	out = append(out, pushRecord(c, src.Namespace, pushName, src.Name, recordKey, template(encode(record), src.Key)))
	return UserResult{Resources: out, RecordKey: recordKey, SecretRef: SecretRef{Namespace: src.Namespace, Name: src.Name}}
}
