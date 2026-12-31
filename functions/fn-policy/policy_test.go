package main

import (
	"strings"
	"testing"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
	admissionv1 "k8s.io/api/admissionregistration/v1"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

func ptr[T any](v T) *T { return &v }

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

var personas = map[string]Persona{
	"platform": {Groups: []string{"acme:platform"}},
	"sre":      {Groups: []string{"acme:sre"}, Users: []string{"oncall"}},
	"prod":     {Groups: []string{"acme:payment"}, Environments: []string{"prod"}},
	"devs":     {Groups: []string{"acme:payment-maintainers"}, Owners: [][2]string{{"acme:payment-maintainers", "payment"}}},
}

func policy(template v1alpha1.XPolicySpecTemplate) v1alpha1.XPolicySpec {
	return v1alpha1.XPolicySpec{Template: ptr(template), ScmOrgs: &[]string{"acme"}}
}

func condition(r Rendered, name string) string {
	for _, c := range r.Policy.Spec.MatchConditions {
		if c.Name == name {
			return c.Expression
		}
	}
	return ""
}

func variable(r Rendered, name string) string {
	for _, v := range r.Policy.Spec.Variables {
		if v.Name == name {
			return v.Expression
		}
	}
	return ""
}

func TestOnlySCMUsersOfTheListedOrgsAreChecked(t *testing.T) {
	c := condition(Render("p", policy(v1alpha1.XPolicySpecTemplateSecretGuard), personas, now), "scm-user")
	for _, want := range []string{"!request.userInfo.username.startsWith('system:')", "['acme:']"} {
		if !strings.Contains(c, want) {
			t.Errorf("scm-user condition %q lacks %q", c, want)
		}
	}
}

func TestTheStandingExemptionSkipsItsPersonasMembers(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateSecretGuard)
	spec.ExemptPersonaRef = &v1alpha1.XPolicySpecExemptPersonaRef{Name: ptr("sre")}
	r := Render("p", spec, personas, now)
	if c := condition(r, "not-exempt"); !strings.Contains(c, "'acme:sre'") || !strings.Contains(c, "'oncall'") {
		t.Errorf("not-exempt = %q; want the sre persona's group and user", c)
	}
	if len(r.Problems) != 0 {
		t.Errorf("problems = %v; want none", r.Problems)
	}
}

func TestATemporaryExemptionAppliesOnlyWhileUntilIsAhead(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateSecretGuard)
	spec.TemporaryExemptPersonaRef = &v1alpha1.XPolicySpecTemporaryExemptPersonaRef{Name: ptr("sre"), Until: ptr(now.Add(time.Hour))}

	before := Render("p", spec, personas, now)
	if condition(before, "not-exempt") == "" || before.ExemptUntil == nil || !before.ExemptUntil.Equal(now.Add(time.Hour)) {
		t.Errorf("before until: not-exempt = %q, ExemptUntil = %v; want the exemption, ending in an hour", condition(before, "not-exempt"), before.ExemptUntil)
	}
	after := Render("p", spec, personas, now.Add(2*time.Hour))
	if condition(after, "not-exempt") != "" || after.ExemptUntil != nil {
		t.Errorf("after until: want no exemption, got %q", condition(after, "not-exempt"))
	}
}

func TestAMissingTrustedPersonaLetsNobodyThroughAndSaysWhy(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateExecGuard)
	spec.PersonaRef = &v1alpha1.XPolicySpecPersonaRef{Name: ptr("ghost")}
	r := Render("p", spec, personas, now)
	if e := r.Policy.Spec.Validations[0].Expression; !strings.Contains(e, "g in []") || !strings.Contains(e, "username in []") {
		t.Errorf("validation = %q; want it to admit no group and no user", e)
	}
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "persona 'ghost' not found") {
		t.Errorf("problems = %v; want the missing persona named", r.Problems)
	}
}

func TestAMissingExemptPersonaExemptsNobody(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateSecretGuard)
	spec.ExemptPersonaRef = &v1alpha1.XPolicySpecExemptPersonaRef{Name: ptr("ghost")}
	r := Render("p", spec, personas, now)
	if condition(r, "not-exempt") != "" {
		t.Error("want no exemption when the exempt persona is missing")
	}
	if len(r.Problems) != 1 {
		t.Errorf("problems = %v; want one", r.Problems)
	}
}

func TestDenyFailsClosedWhileWarnAndAuditFailOpen(t *testing.T) {
	for mode, want := range map[v1alpha1.XPolicySpecMode]admissionv1.FailurePolicyType{
		v1alpha1.XPolicySpecModeDeny: admissionv1.Fail, v1alpha1.XPolicySpecModeWarn: admissionv1.Ignore, v1alpha1.XPolicySpecModeAudit: admissionv1.Ignore,
	} {
		spec := policy(v1alpha1.XPolicySpecTemplateSecretGuard)
		spec.Mode = ptr(mode)
		r := Render("p", spec, personas, now)
		if *r.Policy.Spec.FailurePolicy != want || string(r.Binding.Spec.ValidationActions[0]) != string(mode) {
			t.Errorf("%s: failurePolicy %s, action %v; want %s, [%s]", mode, *r.Policy.Spec.FailurePolicy, r.Binding.Spec.ValidationActions, want, mode)
		}
	}
}

func TestTheNamespaceSelectorScopesTheBindingAndEnvGateKeepsItsOwn(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateEnvGate)
	spec.PersonaRef = &v1alpha1.XPolicySpecPersonaRef{Name: ptr("prod")}
	spec.Environments = &[]string{"prod"}
	spec.NamespaceSelector = &v1alpha1.XPolicySpecNamespaceSelector{MatchLabels: &map[string]string{"team": "payment"}}
	r := Render("gate", spec, personas, now)
	if r.Binding.Spec.MatchResources == nil || r.Binding.Spec.MatchResources.NamespaceSelector.MatchLabels["team"] != "payment" {
		t.Errorf("binding selector = %v; want team=payment", r.Binding.Spec.MatchResources)
	}
	sel := r.Policy.Spec.MatchConstraints.NamespaceSelector
	if sel == nil || sel.MatchExpressions[0].Key != envLabel || sel.MatchExpressions[0].Values[0] != "prod" {
		t.Errorf("policy selector = %v; want %s In [prod]", sel, envLabel)
	}
	if e := r.Policy.Spec.Validations[0].Expression; !strings.Contains(e, "variables.nsEnv in ['prod']") || !strings.Contains(e, "'acme:payment'") {
		t.Errorf("validation = %q; want the prod persona's members and environments", e)
	}
}

func TestOwnerSealAndEnvGateCoverSubresourcesSuchAsScale(t *testing.T) {
	for _, tpl := range []v1alpha1.XPolicySpecTemplate{v1alpha1.XPolicySpecTemplateOwnerSeal, v1alpha1.XPolicySpecTemplateEnvGate} {
		if rule := Render("p", policy(tpl), personas, now).Policy.Spec.MatchConstraints.ResourceRules[0]; rule.Resources[0] != "*/*" {
			t.Errorf("%s: resources = %v; want */*, since * leaves out subresources", tpl, rule.Resources)
		}
	}
}

func TestAnOwnerMappingAddsTheMappedOwnerToTheCallersTeams(t *testing.T) {
	r := Render("seal", policy(v1alpha1.XPolicySpecTemplateOwnerSeal), personas, now)
	if v := variable(r, "teams"); !strings.Contains(v, "[['acme:payment-maintainers', 'payment']]") {
		t.Errorf("teams = %q; want the payment-maintainers → payment mapping", v)
	}
}

func TestOwnerSealOptionsAddTheirRules(t *testing.T) {
	spec := policy(v1alpha1.XPolicySpecTemplateOwnerSeal)
	spec.OwnerPattern, spec.ImmutableOwner = ptr("^[a-z-]+$"), ptr(true)
	if n := len(Render("seal", spec, personas, now).Policy.Spec.Validations); n != 3 {
		t.Errorf("validations = %d; want the owner check, the pattern and immutability", n)
	}
}

func TestRbacGuardGuardsRBACAndPerAuthsOwnKindsOnly(t *testing.T) {
	r := Render("rbac", policy(v1alpha1.XPolicySpecTemplateRbacGuard), personas, now)
	var wxops []string
	for _, rule := range r.Policy.Spec.MatchConstraints.ResourceRules {
		if rule.APIGroups[0] == "wxops.cloud" {
			wxops = rule.Resources
		}
	}
	if strings.Join(wxops, ",") != "xpersonas,xpolicies" {
		t.Errorf("wxops.cloud resources = %v; want PerAuth's kinds only", wxops)
	}
}

// Every expression of every template compiles, with the string extensions Kubernetes enables.
func TestEveryTemplatesCELCompiles(t *testing.T) {
	env, err := cel.NewEnv(
		cel.Variable("request", cel.DynType), cel.Variable("object", cel.DynType), cel.Variable("oldObject", cel.DynType),
		cel.Variable("namespaceObject", cel.DynType), cel.Variable("variables", cel.DynType), ext.Strings(),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range []v1alpha1.XPolicySpecTemplate{
		v1alpha1.XPolicySpecTemplateOwnerSeal, v1alpha1.XPolicySpecTemplateSecretGuard, v1alpha1.XPolicySpecTemplateExecGuard, v1alpha1.XPolicySpecTemplateProtected,
		v1alpha1.XPolicySpecTemplateRbacGuard, v1alpha1.XPolicySpecTemplateNamespaceGuard, v1alpha1.XPolicySpecTemplateEnvGate,
	} {
		spec := policy(tpl)
		spec.ExemptPersonaRef = &v1alpha1.XPolicySpecExemptPersonaRef{Name: ptr("sre")}
		if tpl == v1alpha1.XPolicySpecTemplateExecGuard || tpl == v1alpha1.XPolicySpecTemplateEnvGate {
			spec.PersonaRef = &v1alpha1.XPolicySpecPersonaRef{Name: ptr("prod")}
			spec.Environments = &[]string{"prod"}
		}
		if tpl == v1alpha1.XPolicySpecTemplateOwnerSeal {
			spec.OwnerPattern, spec.ImmutableOwner = ptr("^[a-z-]+$"), ptr(true)
		}
		r := Render("p", spec, personas, now)
		var exprs []string
		for _, c := range r.Policy.Spec.MatchConditions {
			exprs = append(exprs, c.Expression)
		}
		for _, v := range r.Policy.Spec.Variables {
			exprs = append(exprs, v.Expression)
		}
		for _, v := range r.Policy.Spec.Validations {
			exprs = append(exprs, v.Expression, v.MessageExpression)
		}
		for _, e := range exprs {
			if e == "" {
				continue
			}
			if _, iss := env.Compile(e); iss.Err() != nil {
				t.Errorf("%s: %v\n  in: %s", tpl, iss.Err(), e)
			}
		}
	}
}
