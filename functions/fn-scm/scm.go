package main

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
	metav1 "dev.crossplane.io/models/io/k8s/meta/v1"
	tofu "dev.crossplane.io/models/io/upbound/opentofu/v1beta1"
)

//go:embed hcl/gitea.tf
var giteaModule string

//go:embed hcl/github.tf
var githubModule string

// tokenEnv is the variable each Terraform provider reads its token from.
var tokenEnv = map[v1alpha1.XScmConnectionSpecVendor]string{
	v1alpha1.XScmConnectionSpecVendorGitea:  "GITEA_TOKEN",
	v1alpha1.XScmConnectionSpecVendorGithub: "GITHUB_TOKEN",
}

// Workspace is one organisation's read-only discovery, keyed by its composition resource name.
type Workspace struct {
	Key string
	Org string
	Obj tofu.Workspace
}

// Workspaces renders one read-only OpenTofu Workspace per organisation. It makes no API calls.
func Workspaces(name string, spec v1alpha1.XScmConnectionSpec) []Workspace {
	module := giteaModule
	if *spec.Vendor == v1alpha1.XScmConnectionSpecVendorGithub {
		module = githubModule
	}
	ref := spec.Credentials.SecretRef
	key := "token"
	if ref.Key != nil && *ref.Key != "" {
		key = *ref.Key
	}
	maxTeams := 100
	if spec.Discovery.MaxTeams != nil {
		maxTeams = *spec.Discovery.MaxTeams
	}
	prefix := ""
	if spec.Discovery.TeamPrefix != nil {
		prefix = *spec.Discovery.TeamPrefix
	}
	baseURL := ""
	if spec.BaseURL != nil {
		baseURL = *spec.BaseURL
	}

	var out []Workspace
	for _, org := range deref(spec.Discovery.Orgs) {
		label := dnsLabel(org)
		vars := []tofu.WorkspaceSpecForProviderVarsItem{
			{Key: ptr("base_url"), Value: ptr(baseURL)},
			{Key: ptr("org"), Value: ptr(org)},
			{Key: ptr("team_prefix"), Value: ptr(prefix)},
			{Key: ptr("max_teams"), Value: ptr(strconv.Itoa(maxTeams))},
		}
		out = append(out, Workspace{Key: "discovery-" + label, Org: org, Obj: tofu.Workspace{
			APIVersion: ptr(tofu.WorkspaceAPIVersionOpentofuUpboundIoV1Beta1),
			Kind:       ptr(tofu.WorkspaceKindWorkspace),
			Metadata:   &metav1.ObjectMeta{Name: ptr(trim63(name + "-" + label)), Labels: &map[string]string{"wxops.cloud/scm-connection": name}},
			Spec: &tofu.WorkspaceSpec{
				// Data sources only: there is nothing to destroy, and a destroy would need the token, which may already be gone.
				DeletionPolicy:    ptr(tofu.WorkspaceSpecDeletionPolicyOrphan),
				ProviderConfigRef: &tofu.WorkspaceSpecProviderConfigRef{Name: ptr("default")},
				ForProvider: &tofu.WorkspaceSpecForProvider{
					Source:       ptr(tofu.WorkspaceSpecForProviderSourceInline),
					InlineFormat: ptr(tofu.WorkspaceSpecForProviderInlineFormatHCL),
					Module:       ptr(module),
					Vars:         &vars,
					Env: &[]tofu.WorkspaceSpecForProviderEnvItem{{
						Name:         ptr(tokenEnv[*spec.Vendor]),
						SecretKeyRef: &tofu.WorkspaceSpecForProviderEnvItemSecretKeyRef{Namespace: ref.Namespace, Name: ref.Name, Key: ptr(key)},
					}},
				},
			},
		}})
	}
	return out
}

// OrgStatus is one organisation's teams as status reports them.
type OrgStatus struct {
	Name      string       `json:"name"`
	TeamCount int          `json:"teamCount"`
	Truncated bool         `json:"truncated"`
	Teams     []TeamStatus `json:"teams"`
}

// TeamStatus is a team and the login group it stands for.
type TeamStatus struct {
	Name  string `json:"name"`
	Group string `json:"group"`
}

// OrgFromOutputs reads a Workspace's outputs: team_count (after the prefix filter) and teams (capped). ok is false until both are there.
func OrgFromOutputs(org string, outputs map[string]any) (OrgStatus, bool) {
	count, okCount := number(outputs["team_count"])
	names, okTeams := strings_(outputs["teams"])
	if !okCount || !okTeams {
		return OrgStatus{}, false
	}
	s := OrgStatus{Name: org, TeamCount: count, Truncated: len(names) < count, Teams: []TeamStatus{}}
	for _, n := range names {
		s.Teams = append(s.Teams, TeamStatus{Name: n, Group: org + ":" + n})
	}
	return s, true
}

// number reads a Workspace output that is a number, or a string holding one.
func number(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case string:
		i, err := strconv.Atoi(n)
		return i, err == nil
	}
	return 0, false
}

// strings_ reads a Workspace output that is a list of strings, or a JSON string holding one.
func strings_(v any) ([]string, bool) {
	switch l := v.(type) {
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			s, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	case string:
		var out []string
		return out, json.Unmarshal([]byte(l), &out) == nil
	}
	return nil, false
}

var notDNS = regexp.MustCompile(`[^a-z0-9-]+`)

// dnsLabel makes an organisation name usable in a Kubernetes name.
func dnsLabel(s string) string {
	return strings.Trim(notDNS.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func trim63(s string) string {
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

func ptr[T any](v T) *T { return &v }

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}
