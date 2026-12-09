package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

func connection(vendor v1alpha1.XScmConnectionSpecVendor, orgs ...string) v1alpha1.XScmConnectionSpec {
	return v1alpha1.XScmConnectionSpec{
		Vendor:      ptr(vendor),
		BaseURL:     ptr("http://gitea.example:3000"),
		Credentials: &v1alpha1.XScmConnectionSpecCredentials{SecretRef: &v1alpha1.XScmConnectionSpecCredentialsSecretRef{Namespace: ptr("scm"), Name: ptr("gitea-token")}},
		Discovery:   &v1alpha1.XScmConnectionSpecDiscovery{Orgs: &orgs},
	}
}

func vars(w Workspace) map[string]string {
	out := map[string]string{}
	for _, v := range *w.Obj.Spec.ForProvider.Vars {
		out[*v.Key] = *v.Value
	}
	return out
}

func TestOneReadOnlyWorkspacePerOrganisation(t *testing.T) {
	ws := Workspaces("gitea", connection(v1alpha1.XScmConnectionSpecVendorGitea, "acme", "Acme.Labs"))
	if len(ws) != 2 {
		t.Fatalf("got %d Workspaces; want one per org", len(ws))
	}
	if ws[1].Key != "discovery-acme-labs" || *ws[1].Obj.Metadata.Name != "gitea-acme-labs" {
		t.Errorf("key %q, name %q; want a DNS-safe name from the connection and the org", ws[1].Key, *ws[1].Obj.Metadata.Name)
	}
	if v := vars(ws[1]); v["org"] != "Acme.Labs" || v["max_teams"] != "100" || v["team_prefix"] != "" {
		t.Errorf("vars = %v; want the org as typed, the default cap and no prefix", v)
	}
}

func TestTheTokenComesFromTheSecretUnderTheVendorsOwnVariable(t *testing.T) {
	for vendor, env := range map[v1alpha1.XScmConnectionSpecVendor]string{
		v1alpha1.XScmConnectionSpecVendorGitea: "GITEA_TOKEN", v1alpha1.XScmConnectionSpecVendorGithub: "GITHUB_TOKEN",
	} {
		e := (*Workspaces("c", connection(vendor, "acme"))[0].Obj.Spec.ForProvider.Env)[0]
		if *e.Name != env || e.Value != nil || *e.SecretKeyRef.Namespace != "scm" || *e.SecretKeyRef.Name != "gitea-token" || *e.SecretKeyRef.Key != "token" {
			t.Errorf("%s: env = %+v; want %s from secret scm/gitea-token key token, never a value", vendor, e, env)
		}
	}
}

func TestEachVendorGetsItsModuleAndNeitherWritesAnything(t *testing.T) {
	gitea := *Workspaces("c", connection(v1alpha1.XScmConnectionSpecVendorGitea, "acme"))[0].Obj.Spec.ForProvider.Module
	github := *Workspaces("c", connection(v1alpha1.XScmConnectionSpecVendorGithub, "acme"))[0].Obj.Spec.ForProvider.Module
	if !strings.Contains(gitea, `data "gitea_teams"`) || !strings.Contains(github, `data "github_organization_teams"`) {
		t.Error("want the gitea module for gitea and the github module for github")
	}
	resourceBlock := regexp.MustCompile(`(?m)^\s*resource\s+"`)
	for name, m := range map[string]string{"gitea": gitea, "github": github} {
		if resourceBlock.MatchString(m) {
			t.Errorf("%s module declares a resource; it must only read", name)
		}
	}
}

func TestDeletingAConnectionNeverRunsADestroy(t *testing.T) {
	if p := *Workspaces("c", connection(v1alpha1.XScmConnectionSpecVendorGitea, "acme"))[0].Obj.Spec.DeletionPolicy; p != "Orphan" {
		t.Errorf("deletionPolicy = %s; want Orphan — nothing to undo, and the token may already be gone", p)
	}
}

func TestThePrefixAndTheCapReachTheModule(t *testing.T) {
	spec := connection(v1alpha1.XScmConnectionSpecVendorGitea, "acme")
	spec.Discovery.TeamPrefix, spec.Discovery.MaxTeams = ptr("pay"), ptr(5)
	if v := vars(Workspaces("c", spec)[0]); v["team_prefix"] != "pay" || v["max_teams"] != "5" {
		t.Errorf("vars = %v; want team_prefix pay, max_teams 5", v)
	}
}

func TestTeamsBecomeOrgTeamGroupsAndACutListIsMarkedTruncated(t *testing.T) {
	got, ok := OrgFromOutputs("acme", map[string]any{"team_count": float64(3), "teams": []any{"owners", "payment"}})
	want := OrgStatus{Name: "acme", TeamCount: 3, Truncated: true, Teams: []TeamStatus{{"owners", "acme:owners"}, {"payment", "acme:payment"}}}
	if !ok {
		t.Fatal("want the org reported")
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("-want +got:\n%s", diff)
	}
}

func TestOutputsAsStringsAreReadToo(t *testing.T) {
	got, ok := OrgFromOutputs("acme", map[string]any{"team_count": "1", "teams": `["payment"]`})
	if !ok || got.TeamCount != 1 || got.Teams[0].Group != "acme:payment" || got.Truncated {
		t.Errorf("got %+v, %v; want one team acme:payment", got, ok)
	}
}

func TestAnOrgIsNotReportedUntilBothOutputsExist(t *testing.T) {
	if _, ok := OrgFromOutputs("acme", map[string]any{"team_count": float64(1)}); ok {
		t.Error("want nothing reported before the teams output exists")
	}
}

func TestAVeryLongNameStaysAValidKubernetesName(t *testing.T) {
	n := *Workspaces(strings.Repeat("c", 50), connection(v1alpha1.XScmConnectionSpecVendorGitea, strings.Repeat("o", 40)))[0].Obj.Metadata.Name
	if len(n) > 63 || strings.HasSuffix(n, "-") {
		t.Errorf("name %q (%d chars); want at most 63, not ending in '-'", n, len(n))
	}
}
