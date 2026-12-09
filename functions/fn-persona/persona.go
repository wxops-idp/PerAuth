package main

import (
	"sort"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	ownerLabel   = "wxops.cloud/owner"
	tenantLabel  = "wxops.cloud/tenant-namespace"
	personaLabel = "wxops.cloud/persona"
)

// Namespace is the part of a tenant namespace a persona reads.
type Namespace struct {
	Name  string
	Owner string // its wxops.cloud/owner label
}

// Binding is one RoleBinding or ClusterRoleBinding to compose, keyed by its composition resource name.
type Binding struct {
	Key                string
	RoleBinding        *rbacv1.RoleBinding
	ClusterRoleBinding *rbacv1.ClusterRoleBinding
}

// Result is everything a persona resolves to.
type Result struct {
	Subjects []rbacv1.Subject
	Bindings []Binding
}

// Resolve turns a persona's spec and the tenant namespaces into its subjects and bindings. It makes no API calls.
func Resolve(persona string, spec v1alpha1.XPersonaSpec, namespaces []Namespace) Result {
	m := v1alpha1.XPersonaSpecMembers{}
	if spec.Members != nil {
		m = *spec.Members
	}
	teams := sortedUnique(deref(m.Teams))
	groups := sortedUnique(append(append([]string{}, teams...), deref(m.Groups)...))
	users := sortedUnique(deref(m.Users))

	subjects := make([]rbacv1.Subject, 0, len(groups)+len(users))
	for _, g := range groups {
		subjects = append(subjects, rbacv1.Subject{Kind: rbacv1.GroupKind, Name: g, APIGroup: rbacv1.GroupName})
	}
	for _, u := range users {
		subjects = append(subjects, rbacv1.Subject{Kind: rbacv1.UserKind, Name: u, APIGroup: rbacv1.GroupName})
	}
	for _, sa := range deref(m.ServiceAccounts) {
		subjects = append(subjects, rbacv1.Subject{Kind: rbacv1.ServiceAccountKind, Name: str(sa.Name), Namespace: str(sa.Namespace)})
	}

	// Every owner a team stands for: its own team name, plus the owners it is mapped to.
	ownersOf := map[string][]string{}
	for _, t := range teams {
		ownersOf[t] = []string{t[strings.Index(t, ":")+1:]}
	}
	for _, o := range deref(m.Owners) {
		ownersOf[str(o.Team)] = append(ownersOf[str(o.Team)], str(o.Owner))
	}

	var bindings []Binding
	for _, b := range deref(spec.Bindings) {
		role := string(*b.Role)
		roleRef := rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role}
		name := "wxops-" + persona + "-" + roleSlug(role)
		meta := func(ns string) metav1.ObjectMeta {
			return metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{personaLabel: persona}}
		}

		switch scopeOf(b) {
		case v1alpha1.XPersonaSpecBindingsItemScopeCluster:
			if len(subjects) > 0 {
				bindings = append(bindings, Binding{Key: "clusterrolebinding-" + roleSlug(role), ClusterRoleBinding: &rbacv1.ClusterRoleBinding{
					TypeMeta: typeMeta("ClusterRoleBinding"), ObjectMeta: meta(""), Subjects: subjects, RoleRef: roleRef,
				}})
			}
		case v1alpha1.XPersonaSpecBindingsItemScopeNamespaces:
			for _, ns := range deref(b.Namespaces) {
				bindings = append(bindings, roleBinding(ns, role, meta(ns), subjects, roleRef))
			}
		default: // owned: each tenant namespace gets the member teams that own it — never groups, users or service accounts
			for _, ns := range namespaces {
				var owning []rbacv1.Subject
				for _, t := range teams {
					if contains(ownersOf[t], ns.Owner) {
						owning = append(owning, rbacv1.Subject{Kind: rbacv1.GroupKind, Name: t, APIGroup: rbacv1.GroupName})
					}
				}
				if len(owning) > 0 {
					bindings = append(bindings, roleBinding(ns.Name, role, meta(ns.Name), owning, roleRef))
				}
			}
		}
	}
	return Result{Subjects: subjects, Bindings: bindings}
}

func roleBinding(ns, role string, meta metav1.ObjectMeta, subjects []rbacv1.Subject, roleRef rbacv1.RoleRef) Binding {
	return Binding{Key: "rolebinding-" + ns + "-" + roleSlug(role), RoleBinding: &rbacv1.RoleBinding{
		TypeMeta: typeMeta("RoleBinding"), ObjectMeta: meta, Subjects: subjects, RoleRef: roleRef,
	}}
}

// roleSlug makes a role part of a name: wxops:persona-owners → persona-owners. A binding's roleRef cannot change, so a new role means a new binding.
func roleSlug(role string) string {
	return strings.ReplaceAll(strings.TrimPrefix(role, "wxops:"), ":", "-")
}

func scopeOf(b v1alpha1.XPersonaSpecBindingsItem) v1alpha1.XPersonaSpecBindingsItemScope {
	if b.Scope == nil {
		return v1alpha1.XPersonaSpecBindingsItemScopeOwned
	}
	return *b.Scope
}

func typeMeta(kind string) metav1.TypeMeta {
	return metav1.TypeMeta{APIVersion: rbacv1.SchemeGroupVersion.String(), Kind: kind}
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func sortedUnique(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
