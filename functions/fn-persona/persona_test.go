package main

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	rbacv1 "k8s.io/api/rbac/v1"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

func ptr[T any](v T) *T { return &v }

func group(n string) rbacv1.Subject {
	return rbacv1.Subject{Kind: "Group", Name: n, APIGroup: rbacv1.GroupName}
}
func user(n string) rbacv1.Subject {
	return rbacv1.Subject{Kind: "User", Name: n, APIGroup: rbacv1.GroupName}
}

func binding(role string, scope v1alpha1.XPersonaSpecBindingsItemScope, ns ...string) v1alpha1.XPersonaSpecBindingsItem {
	b := v1alpha1.XPersonaSpecBindingsItem{Role: ptr(v1alpha1.XPersonaSpecBindingsItemRole(role)), Scope: ptr(scope)}
	if len(ns) > 0 {
		b.Namespaces = &ns
	}
	return b
}

// where lists each composed binding as "<namespace or *>:<subject>,…" so a test reads like the RBAC it expects.
func where(r Result) map[string][]string {
	out := map[string][]string{}
	for _, b := range r.Bindings {
		ns, subs := "*", []rbacv1.Subject(nil)
		if b.RoleBinding != nil {
			ns, subs = b.RoleBinding.Namespace, b.RoleBinding.Subjects
		} else {
			subs = b.ClusterRoleBinding.Subjects
		}
		for _, s := range subs {
			out[ns] = append(out[ns], s.Name)
		}
	}
	return out
}

var tenants = []Namespace{{Name: "payment-dev", Owner: "payment"}, {Name: "search-dev", Owner: "search"}, {Name: "checkout-dev", Owner: "checkout"}}

func TestResolve(t *testing.T) {
	owned, namespaces, cluster := v1alpha1.XPersonaSpecBindingsItemScopeOwned, v1alpha1.XPersonaSpecBindingsItemScopeNamespaces, v1alpha1.XPersonaSpecBindingsItemScopeCluster

	cases := map[string]struct {
		spec         v1alpha1.XPersonaSpec
		wantSubjects []rbacv1.Subject
		wantWhere    map[string][]string
	}{
		"teams, groups, users and service accounts become subjects; groups and users sorted and de-duplicated": {
			spec: v1alpha1.XPersonaSpec{Members: &v1alpha1.XPersonaSpecMembers{
				Teams: &[]string{"acme:search", "acme:payment"}, Groups: &[]string{"sre", "acme:payment"},
				Users: &[]string{"bob", "alice", "bob"}, ServiceAccounts: &[]v1alpha1.XPersonaSpecMembersServiceAccountsItem{{Namespace: ptr("agents"), Name: ptr("reviewer")}},
			}},
			wantSubjects: []rbacv1.Subject{group("acme:payment"), group("acme:search"), group("sre"), user("alice"), user("bob"),
				{Kind: "ServiceAccount", Name: "reviewer", Namespace: "agents"}},
			wantWhere: map[string][]string{},
		},
		"scope owned binds a team in each tenant namespace it owns, and nowhere else": {
			spec: v1alpha1.XPersonaSpec{
				Members:  &v1alpha1.XPersonaSpecMembers{Teams: &[]string{"acme:payment", "acme:search"}},
				Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding("wxops:persona-developers", owned)},
			},
			wantSubjects: []rbacv1.Subject{group("acme:payment"), group("acme:search")},
			wantWhere:    map[string][]string{"payment-dev": {"acme:payment"}, "search-dev": {"acme:search"}},
		},
		"an owner mapping lets a team also bind in the namespaces of the owner it maps to": {
			spec: v1alpha1.XPersonaSpec{
				Members: &v1alpha1.XPersonaSpecMembers{
					Teams:  &[]string{"acme:payment-maintainers"},
					Owners: &[]v1alpha1.XPersonaSpecMembersOwnersItem{{Team: ptr("acme:payment-maintainers"), Owner: ptr("payment")}},
				},
				Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding("wxops:persona-owners", owned)},
			},
			wantSubjects: []rbacv1.Subject{group("acme:payment-maintainers")},
			wantWhere:    map[string][]string{"payment-dev": {"acme:payment-maintainers"}},
		},
		"scope owned binds teams only, never groups, users or service accounts": {
			spec: v1alpha1.XPersonaSpec{
				Members:  &v1alpha1.XPersonaSpecMembers{Groups: &[]string{"acme:payment"}, Users: &[]string{"alice"}},
				Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding("wxops:persona-viewers", owned)},
			},
			wantSubjects: []rbacv1.Subject{group("acme:payment"), user("alice")},
			wantWhere:    map[string][]string{},
		},
		"scope namespaces binds every subject in each listed namespace": {
			spec: v1alpha1.XPersonaSpec{
				Members:  &v1alpha1.XPersonaSpecMembers{Groups: &[]string{"sre"}, Users: &[]string{"alice"}},
				Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding("wxops:persona-viewers", namespaces, "observability", "tools")},
			},
			wantSubjects: []rbacv1.Subject{group("sre"), user("alice")},
			wantWhere:    map[string][]string{"observability": {"sre", "alice"}, "tools": {"sre", "alice"}},
		},
		"scope cluster binds every subject once, cluster-wide": {
			spec: v1alpha1.XPersonaSpec{
				Members:  &v1alpha1.XPersonaSpecMembers{Teams: &[]string{"acme:platform"}},
				Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding("wxops:platform-admin", cluster)},
			},
			wantSubjects: []rbacv1.Subject{group("acme:platform")},
			wantWhere:    map[string][]string{"*": {"acme:platform"}},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := Resolve("devs", tc.spec, tenants)
			if diff := cmp.Diff(tc.wantSubjects, got.Subjects); diff != "" {
				t.Errorf("subjects -want +got:\n%s", diff)
			}
			if diff := cmp.Diff(tc.wantWhere, where(got)); diff != "" {
				t.Errorf("bindings -want +got:\n%s", diff)
			}
		})
	}
}

func TestOnlyBindingsAreEmittedNeverRoles(t *testing.T) {
	spec := v1alpha1.XPersonaSpec{
		Members: &v1alpha1.XPersonaSpecMembers{Teams: &[]string{"acme:payment"}},
		Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{
			binding("wxops:persona-owners", v1alpha1.XPersonaSpecBindingsItemScopeOwned),
			binding("wxops:platform-view", v1alpha1.XPersonaSpecBindingsItemScopeCluster),
		},
	}
	for _, b := range Resolve("devs", spec, tenants).Bindings {
		if (b.RoleBinding == nil) == (b.ClusterRoleBinding == nil) {
			t.Fatalf("%s: want exactly one RoleBinding or ClusterRoleBinding", b.Key)
		}
		ref := rbacv1.RoleRef{}
		if b.RoleBinding != nil {
			ref = b.RoleBinding.RoleRef
		} else {
			ref = b.ClusterRoleBinding.RoleRef
		}
		if ref.Kind != "ClusterRole" || ref.Name == "cluster-admin" {
			t.Errorf("%s binds %s %q; want one of PerAuth's ClusterRoles", b.Key, ref.Kind, ref.Name)
		}
	}
}

func TestTheRoleIsPartOfTheBindingNameSoChangingItReplacesTheBinding(t *testing.T) {
	spec := func(role string) v1alpha1.XPersonaSpec {
		return v1alpha1.XPersonaSpec{
			Members:  &v1alpha1.XPersonaSpecMembers{Teams: &[]string{"acme:payment"}},
			Bindings: &[]v1alpha1.XPersonaSpecBindingsItem{binding(role, v1alpha1.XPersonaSpecBindingsItemScopeOwned)},
		}
	}
	a := Resolve("devs", spec("wxops:persona-viewers"), tenants).Bindings[0]
	b := Resolve("devs", spec("wxops:persona-owners"), tenants).Bindings[0]
	if a.Key == b.Key || a.RoleBinding.Name == b.RoleBinding.Name {
		t.Errorf("want different keys and names for different roles, got %q/%q and %q/%q", a.Key, a.RoleBinding.Name, b.Key, b.RoleBinding.Name)
	}
	if b.RoleBinding.Name != "wxops-devs-persona-owners" {
		t.Errorf("name = %q, want wxops-devs-persona-owners", b.RoleBinding.Name)
	}
}
