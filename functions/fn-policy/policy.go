package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	ownerLabel     = "wxops.cloud/owner"
	tenantLabel    = "wxops.cloud/tenant-namespace"
	envLabel       = "wxops.cloud/environment"
	protectedLabel = "wxops.cloud/protected"
	messagePrefix  = "perauth: "

	everything = "*/*" // every resource and its subresources; "*" alone leaves out subresources, such as deployments/scale
)

// perauthKinds are the wxops.cloud resources rbac-guard keeps for the platform team. Other projects in the group are not guarded here.
var perauthKinds = []string{"xpersonas", "xpolicies"}

// Persona is what a policy reads from an XPersona.
type Persona struct {
	Groups       []string
	Users        []string
	Environments []string
	Owners       [][2]string // [team group, owner it also owns]
}

// Rendered is a policy's admission objects, and why it is stricter than asked. The vap engine fills Policy and Binding; kyverno fills Kyverno.
type Rendered struct {
	Policy      *admissionv1.ValidatingAdmissionPolicy
	Binding     *admissionv1.ValidatingAdmissionPolicyBinding
	Kyverno     *unstructured.Unstructured
	Problems    []string
	ExemptUntil *time.Time // while the temporary exemption is in force
}

// Render turns an XPolicy into its admission objects: a ValidatingAdmissionPolicy and its binding, or one Kyverno policy. personas holds every
// XPersona by name. It makes no API calls.
func Render(name string, spec v1alpha1.XPolicySpec, personas map[string]Persona, now time.Time) Rendered {
	r := Rendered{}
	template := *spec.Template
	orgs := deref(spec.ScmOrgs)
	kyverno := spec.Engine != nil && *spec.Engine == v1alpha1.XPolicySpecEngineKyverno

	// A missing persona makes the policy stricter, never looser: it lets nobody through, or exempts nobody — and says so.
	persona := func(ref *string, role, consequence string) (Persona, bool) {
		if ref == nil || *ref == "" {
			return Persona{}, false
		}
		p, ok := personas[*ref]
		if !ok {
			r.Problems = append(r.Problems, fmt.Sprintf("%s persona '%s' not found — %s", role, *ref, consequence))
		}
		return p, ok
	}
	trusted := func() Persona {
		p, _ := persona(refName(spec.PersonaRef), "trusted", string(template)+" lets nobody through until it exists")
		return p
	}

	// Who is never checked: the standing exemption always. The temporary one: on vap, while `until` is ahead when rendered (VAP has no clock); on
	// kyverno, inside each validation, against Kyverno's own clock.
	var exemptGroups, exemptUsers []string
	if spec.ExemptPersonaRef != nil {
		if p, ok := persona(spec.ExemptPersonaRef.Name, "exempt", "nobody is exempt until it exists"); ok {
			exemptGroups, exemptUsers = append(exemptGroups, p.Groups...), append(exemptUsers, p.Users...)
		}
	}
	var timed *timedExemption
	if t := spec.TemporaryExemptPersonaRef; t != nil && t.Until != nil && t.Until.After(now) {
		if p, ok := persona(t.Name, "temporarily exempt", "nobody is exempt until it exists"); ok {
			until := *t.Until
			r.ExemptUntil = &until
			if kyverno {
				timed = &timedExemption{who: isMember(p.Groups, p.Users), until: until}
			} else {
				exemptGroups, exemptUsers = append(exemptGroups, p.Groups...), append(exemptUsers, p.Users...)
			}
		}
	}

	conditions := []admissionv1.MatchCondition{{Name: "scm-user", Expression: isScmUser(orgs)}}
	if len(exemptGroups)+len(exemptUsers) > 0 {
		conditions = append(conditions, admissionv1.MatchCondition{Name: "not-exempt", Expression: "!(" + isMember(exemptGroups, exemptUsers) + ")"})
	}

	policyName := "wxops-" + name
	labels := map[string]string{"wxops.cloud/policy": name, "wxops.cloud/template": string(template)}
	mode := admissionv1.Deny
	if spec.Mode != nil {
		mode = admissionv1.ValidationAction(*spec.Mode)
	}

	if template == v1alpha1.XPolicySpecTemplateOwnerStamp { // kyverno only: it mutates
		r.Kyverno = ownerStamp(policyName, labels, selector(spec.NamespaceSelector))
		return r
	}

	var spec_ admissionv1.ValidatingAdmissionPolicySpec
	switch template {
	case v1alpha1.XPolicySpecTemplateOwnerSeal:
		spec_ = ownerSeal(orgs, personas, spec)
	case v1alpha1.XPolicySpecTemplateSecretGuard:
		spec_ = refuse(rules(op("CREATE", "UPDATE", "DELETE"), []string{""}, "secrets"), "Secrets are written by External Secrets Operator from OpenBao, not by hand")
	case v1alpha1.XPolicySpecTemplateProtected:
		spec_ = protected()
	case v1alpha1.XPolicySpecTemplateRbacGuard:
		spec_ = refuse(append(
			rules(op("CREATE", "UPDATE", "DELETE"), []string{"rbac.authorization.k8s.io"}, "roles", "rolebindings", "clusterroles", "clusterrolebindings"),
			rules(op("CREATE", "UPDATE", "DELETE"), []string{"wxops.cloud"}, perauthKinds...)...,
		), "bindings come from XPersona, and personas and policies are the platform team's — not written by hand")
	case v1alpha1.XPolicySpecTemplateNamespaceGuard:
		spec_ = namespaceGuard()
	case v1alpha1.XPolicySpecTemplateExecGuard:
		spec_ = execGuard(orgs, personas, trusted(), str(refName(spec.PersonaRef)))
	case v1alpha1.XPolicySpecTemplateEnvGate:
		spec_ = envGate(trusted(), str(refName(spec.PersonaRef)), deref(spec.Environments))
	case v1alpha1.XPolicySpecTemplateSaGuard: // kyverno only: it reads ServiceAccounts at admission
		spec_ = saGuard(orgs, personas)
	}
	spec_.MatchConditions = append(spec_.MatchConditions, conditions...)
	fail := admissionv1.Fail
	if mode != admissionv1.Deny {
		fail = admissionv1.Ignore
	}
	spec_.FailurePolicy = &fail

	if kyverno {
		r.Kyverno = kyvernoValidating(policyName, labels, spec_, mode, selector(spec.NamespaceSelector), timed)
		return r
	}
	r.Policy = &admissionv1.ValidatingAdmissionPolicy{
		TypeMeta:   metav1.TypeMeta{APIVersion: admissionv1.SchemeGroupVersion.String(), Kind: "ValidatingAdmissionPolicy"},
		ObjectMeta: metav1.ObjectMeta{Name: policyName, Labels: labels},
		Spec:       spec_,
	}
	binding := admissionv1.ValidatingAdmissionPolicyBindingSpec{PolicyName: policyName, ValidationActions: []admissionv1.ValidationAction{mode}}
	if sel := selector(spec.NamespaceSelector); sel != nil {
		binding.MatchResources = &admissionv1.MatchResources{NamespaceSelector: sel}
	}
	r.Binding = &admissionv1.ValidatingAdmissionPolicyBinding{
		TypeMeta:   metav1.TypeMeta{APIVersion: admissionv1.SchemeGroupVersion.String(), Kind: "ValidatingAdmissionPolicyBinding"},
		ObjectMeta: metav1.ObjectMeta{Name: policyName, Labels: labels},
		Spec:       binding,
	}
	return r
}

// ── templates ───────────────────────────────────────────────────────────────

func ownerSeal(orgs []string, personas map[string]Persona, spec v1alpha1.XPolicySpec) admissionv1.ValidatingAdmissionPolicySpec {
	validations := []admissionv1.Validation{{
		Expression: "(request.operation == 'DELETE' || variables.newOwner in variables.teams) && (request.operation == 'CREATE' || variables.oldOwner in variables.teams)",
		MessageExpression: "'" + messagePrefix + "owner ' + (request.operation == 'DELETE' ? variables.oldOwner : variables.newOwner) + " +
			"' is not one of your teams [' + variables.teams.join(', ') + ']'",
	}}
	if spec.OwnerPattern != nil && *spec.OwnerPattern != "" {
		validations = append(validations, admissionv1.Validation{
			Expression: "request.operation == 'DELETE' || variables.newOwner.matches(" + quote(*spec.OwnerPattern) + ")",
			Message:    messagePrefix + "the " + ownerLabel + " label must match " + *spec.OwnerPattern,
		})
	}
	if spec.ImmutableOwner != nil && *spec.ImmutableOwner {
		validations = append(validations, admissionv1.Validation{
			Expression: "request.operation != 'UPDATE' || variables.newOwner == variables.oldOwner",
			Message:    messagePrefix + "the " + ownerLabel + " label is immutable",
		})
	}
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{
			ResourceRules:        rules(op("CREATE", "UPDATE", "DELETE"), []string{"*"}, everything),
			ExcludeResourceRules: excludeRules(),
		},
		MatchConditions: []admissionv1.MatchCondition{notExcluded()},
		Variables:       []admissionv1.Variable{teamsVar(orgs, personas), nsOwnerVar(), ownerVar("newOwner", "object"), ownerVar("oldOwner", "oldObject")},
		Validations:     validations,
	}
}

// protected cannot see a scale: a Scale carries none of its workload's labels. That is why deploy/roles.yaml grants no */scale.
func protected() admissionv1.ValidatingAdmissionPolicySpec {
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{
			ResourceRules:        rules(op("UPDATE", "DELETE"), []string{"*"}, "*"),
			ExcludeResourceRules: excludeRules(),
		},
		MatchConditions: []admissionv1.MatchCondition{notExcluded()},
		Validations: []admissionv1.Validation{{
			Expression: "!(has(oldObject.metadata.labels) && " + quote(protectedLabel) + " in oldObject.metadata.labels && oldObject.metadata.labels[" + quote(protectedLabel) + "] == 'true')",
			Message:    messagePrefix + "this object is protected (" + protectedLabel + ") — the platform team changes it",
		}},
	}
}

func namespaceGuard() admissionv1.ValidatingAdmissionPolicySpec {
	guarded := list([]string{ownerLabel, tenantLabel, envLabel})
	label := func(obj string) string {
		return "(has(" + obj + ".metadata.labels) && k in " + obj + ".metadata.labels ? " + obj + ".metadata.labels[k] : '')"
	}
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{ResourceRules: rules(op("CREATE", "UPDATE", "DELETE"), []string{""}, "namespaces")},
		Validations: []admissionv1.Validation{
			{Expression: "request.operation == 'UPDATE'", Message: messagePrefix + "Namespaces are created and deleted by the platform team"},
			{
				Expression: "request.operation != 'UPDATE' || " + guarded + ".all(k, " + label("object") + " == " + label("oldObject") + ")",
				Message:    messagePrefix + "a Namespace's " + ownerLabel + ", " + tenantLabel + " and " + envLabel + " labels change only by the platform team",
			},
		},
	}
}

func execGuard(orgs []string, personas map[string]Persona, trusted Persona, trustedName string) admissionv1.ValidatingAdmissionPolicySpec {
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{ResourceRules: rules(op("CONNECT"), []string{""}, "pods/exec", "pods/attach", "pods/portforward")},
		Variables:        []admissionv1.Variable{teamsVar(orgs, personas), nsOwnerVar()},
		Validations: []admissionv1.Validation{{
			Expression: "(" + isMember(trusted.Groups, trusted.Users) + ") && variables.nsOwner in variables.teams",
			Message:    messagePrefix + "exec, attach and port-forward are for the members of persona '" + trustedName + "', in a namespace one of their teams owns",
		}},
	}
}

func envGate(trusted Persona, trustedName string, environments []string) admissionv1.ValidatingAdmissionPolicySpec {
	namespaced := admissionv1.NamespacedScope
	all := rules(op("CREATE", "UPDATE", "DELETE"), []string{"*"}, everything)
	connect := rules(op("CONNECT"), []string{""}, "pods/exec", "pods/attach", "pods/portforward")
	for i := range all {
		all[i].Scope = &namespaced
	}
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{
			NamespaceSelector:    &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{Key: envLabel, Operator: metav1.LabelSelectorOpIn, Values: environments}}},
			ResourceRules:        append(all, connect...),
			ExcludeResourceRules: excludeRules(),
		},
		MatchConditions: []admissionv1.MatchCondition{notExcluded()},
		Variables: []admissionv1.Variable{{Name: "nsEnv", Expression: "namespaceObject != null && has(namespaceObject.metadata.labels) && " + quote(envLabel) +
			" in namespaceObject.metadata.labels ? namespaceObject.metadata.labels[" + quote(envLabel) + "] : ''"}},
		Validations: []admissionv1.Validation{{
			Expression: "(" + isMember(trusted.Groups, trusted.Users) + ") && variables.nsEnv in " + list(trusted.Environments),
			MessageExpression: "'" + messagePrefix + "' + variables.nsEnv + ' is a guarded environment — changes here are for members of persona " +
				strings.ReplaceAll(trustedName, "'", "") + " whose environments include it; everyone else goes through Git'",
		}},
	}
}

func refuse(resourceRules []admissionv1.NamedRuleWithOperations, why string) admissionv1.ValidatingAdmissionPolicySpec {
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{ResourceRules: resourceRules},
		Validations:      []admissionv1.Validation{{Expression: "false", Message: messagePrefix + why}},
	}
}

// ── CEL building blocks ─────────────────────────────────────────────────────

// isScmUser: never a system: user, and at least one "<org>:…" group of a listed org.
func isScmUser(orgs []string) string {
	prefixes := make([]string, len(orgs))
	for i, o := range orgs {
		prefixes[i] = o + ":"
	}
	return "!request.userInfo.username.startsWith('system:') && request.userInfo.groups.exists(g, " + list(prefixes) + ".exists(p, g.startsWith(p)))"
}

func isMember(groups, users []string) string {
	return "request.userInfo.groups.exists(g, g in " + list(groups) + ") || request.userInfo.username in " + list(users)
}

// teamsVar: the caller's teams — the part after ":" of each group of a listed org — plus the owners those teams are mapped to (ADR-006).
func teamsVar(orgs []string, personas map[string]Persona) admissionv1.Variable {
	prefixes := make([]string, len(orgs))
	for i, o := range orgs {
		prefixes[i] = o + ":"
	}
	expr := "request.userInfo.groups.filter(g, " + list(prefixes) + ".exists(p, g.startsWith(p))).map(g, g.substring(g.indexOf(':') + 1))"
	if pairs := ownerPairs(personas); len(pairs) > 0 {
		expr += " + " + pairs + ".filter(p, p[0] in request.userInfo.groups).map(p, p[1])"
	}
	return admissionv1.Variable{Name: "teams", Expression: expr}
}

// ownerPairs is every persona's owner mapping as a CEL list of [group, owner], sorted so the policy does not change between renders.
func ownerPairs(personas map[string]Persona) string {
	seen := map[[2]string]bool{}
	var pairs [][2]string
	for _, p := range personas {
		for _, o := range p.Owners {
			if !seen[o] {
				seen[o] = true
				pairs = append(pairs, o)
			}
		}
	}
	if len(pairs) == 0 {
		return ""
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i][0]+"\x00"+pairs[i][1] < pairs[j][0]+"\x00"+pairs[j][1] })
	items := make([]string, len(pairs))
	for i, p := range pairs {
		items[i] = "[" + quote(p[0]) + ", " + quote(p[1]) + "]"
	}
	return "[" + strings.Join(items, ", ") + "]"
}

func nsOwnerVar() admissionv1.Variable {
	return admissionv1.Variable{Name: "nsOwner", Expression: "namespaceObject != null && has(namespaceObject.metadata.labels) && " + quote(ownerLabel) +
		" in namespaceObject.metadata.labels ? namespaceObject.metadata.labels[" + quote(ownerLabel) + "] : ''"}
}

// ownerVar: an object's owner label, or its namespace's when it has none; ” when there is no object.
func ownerVar(name, obj string) admissionv1.Variable {
	return admissionv1.Variable{Name: name, Expression: "(" + obj + " != null ? (has(" + obj + ".metadata.labels) && " + quote(ownerLabel) + " in " + obj +
		".metadata.labels ? " + obj + ".metadata.labels[" + quote(ownerLabel) + "] : variables.nsOwner) : '')"}
}

// Requests that carry no owner by nature: access and token reviews, Pinniped's login APIs, events and leases.
var excludedGroups = []string{"authentication.k8s.io", "authorization.k8s.io", "login.concierge.pinniped.dev", "identity.concierge.pinniped.dev"}

func excludeRules() []admissionv1.NamedRuleWithOperations {
	return append(append(rules(op("*"), excludedGroups, "*"),
		rules(op("*"), []string{"", "events.k8s.io"}, "events")...),
		rules(op("*"), []string{"coordination.k8s.io"}, "leases")...)
}

func notExcluded() admissionv1.MatchCondition {
	return admissionv1.MatchCondition{Name: "not-excluded", Expression: "!(request.resource.group in " + list(excludedGroups) + ") && !(request.resource.resource in ['events', 'leases'])"}
}

func rules(ops []admissionv1.OperationType, groups []string, resources ...string) []admissionv1.NamedRuleWithOperations {
	return []admissionv1.NamedRuleWithOperations{{RuleWithOperations: admissionv1.RuleWithOperations{
		Operations: ops,
		Rule:       admissionv1.Rule{APIGroups: groups, APIVersions: []string{"*"}, Resources: resources},
	}}}
}

func op(ops ...string) []admissionv1.OperationType {
	out := make([]admissionv1.OperationType, len(ops))
	for i, o := range ops {
		out[i] = admissionv1.OperationType(o)
	}
	return out
}

func selector(s *v1alpha1.XPolicySpecNamespaceSelector) *metav1.LabelSelector {
	if s == nil || (s.MatchLabels == nil && s.MatchExpressions == nil) {
		return nil
	}
	out := &metav1.LabelSelector{}
	if s.MatchLabels != nil {
		out.MatchLabels = *s.MatchLabels
	}
	for _, e := range deref(s.MatchExpressions) {
		out.MatchExpressions = append(out.MatchExpressions, metav1.LabelSelectorRequirement{
			Key: str(e.Key), Operator: metav1.LabelSelectorOperator(*e.Operator), Values: deref(e.Values),
		})
	}
	return out
}

// quote makes a CEL string literal.
func quote(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", `\'`) + "'"
}

func list(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = quote(x)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

func refName(r *v1alpha1.XPolicySpecPersonaRef) *string {
	if r == nil {
		return nil
	}
	return r.Name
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
