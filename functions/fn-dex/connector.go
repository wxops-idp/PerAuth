package main

import (
	"fmt"
	"net/url"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// Scm is what a connector needs from its XScmConnection.
type Scm struct {
	Name    string
	Vendor  string
	BaseURL string
	OAuth   *SecretRef
	Orgs    []ScmOrg
}

// ScmOrg is one organisation and the teams discovery found in it.
type ScmOrg struct {
	Name  string
	Teams []string
}

// ScmFrom reads an XScmConnection's spec and its discovered teams.
func ScmFrom(obj map[string]any) Scm {
	meta, _ := obj["metadata"].(map[string]any)
	spec, _ := obj["spec"].(map[string]any)
	status, _ := obj["status"].(map[string]any)
	s := Scm{Name: str(meta, "name", ""), Vendor: str(spec, "vendor", ""), BaseURL: str(spec, "baseURL", "")}
	if o, ok := spec["oauth"].(map[string]any); ok {
		if r, ok := o["secretRef"].(map[string]any); ok {
			s.OAuth = &SecretRef{Namespace: str(r, "namespace", ""), Name: str(r, "name", "")}
		}
	}
	orgs, _ := status["orgs"].([]any)
	for _, o := range orgs {
		om, _ := o.(map[string]any)
		org := ScmOrg{Name: str(om, "name", "")}
		teams, _ := om["teams"].([]any)
		for _, t := range teams {
			if tm, ok := t.(map[string]any); ok {
				org.Teams = append(org.Teams, str(tm, "name", ""))
			}
		}
		s.Orgs = append(s.Orgs, org)
	}
	return s
}

// ConnectorResult is what an XDexConnector composes. Reason says why nothing is composed.
type ConnectorResult struct {
	Resources []Resource
	RecordKey string
	TeamCount int
	Reason    string
}

// Connector composes an XDexConnector: one record, rendered from the OAuth app's Secret, that lets only members of the discovered teams log in.
// An org with no discovered teams is left out — Dex would otherwise let every member of it in.
func Connector(name string, spec v1alpha1.XDexConnectorSpec, c Connection, s Scm) ConnectorResult {
	id := *spec.ConnectorID
	r := ConnectorResult{RecordKey: c.Prefix + "/connectors/" + id}
	if s.OAuth == nil {
		r.Reason = fmt.Sprintf("XScmConnection %s has no oauth.secretRef", s.Name)
		return r
	}
	var orgs []any
	for _, o := range s.Orgs {
		if len(o.Teams) == 0 {
			continue
		}
		orgs = append(orgs, map[string]any{"name": o.Name, "teams": o.Teams})
		r.TeamCount += len(o.Teams)
	}
	if r.TeamCount == 0 {
		r.Reason = fmt.Sprintf("XScmConnection %s has discovered no teams yet, so nobody could log in", s.Name)
		return r
	}

	config := map[string]any{
		"clientID":      placeholder("client-id"),
		"clientSecret":  placeholder("client-secret"),
		"redirectURI":   c.CallbackURL(),
		"orgs":          orgs,
		"loadAllGroups": false,
		"useLoginAsID":  false,
	}
	switch s.Vendor {
	case "gitea":
		config["baseURL"] = s.BaseURL
	case "github":
		// Groups are <org>:<team slug>, as discovery reports them. GitHub Enterprise is named by its host.
		config["teamNameField"] = "slug"
		if u, err := url.Parse(s.BaseURL); err == nil && u.Host != "" && u.Host != "api.github.com" {
			config["hostName"] = u.Host
		}
	}
	record := map[string]any{"type": s.Vendor, "id": id, "name": deref(spec.DisplayName, id), "config": encode(config)}
	r.Resources = []Resource{pushRecord(c, s.OAuth.Namespace, trim253("dex-connector-"+name), s.OAuth.Name, r.RecordKey,
		template(encode(record), "client-id", "client-secret"))}
	return r
}
