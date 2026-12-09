package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/resource"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

func onKyverno(template v1alpha1.XPolicySpecTemplate) v1alpha1.XPolicySpec {
	s := policy(template)
	s.Engine = ptr(v1alpha1.XPolicySpecEngineKyverno)
	return s
}

func field(u *unstructured.Unstructured, path ...string) any {
	v, _, _ := unstructured.NestedFieldNoCopy(u.Object, path...)
	return v
}

func kyvernoValidations(u *unstructured.Unstructured) []string {
	var out []string
	vs, _, _ := unstructured.NestedSlice(u.Object, "spec", "validations")
	for _, v := range vs {
		out = append(out, v.(map[string]any)["expression"].(string))
	}
	return out
}

func TestTheKyvernoEngineRendersOneValidatingPolicyWithTheModeInside(t *testing.T) {
	spec := onKyverno(v1alpha1.XPolicySpecTemplateSecretGuard)
	spec.Mode = ptr(v1alpha1.XPolicySpecModeWarn)
	r := Render("secrets", spec, personas, now)
	if r.Policy != nil || r.Binding != nil || r.Kyverno == nil {
		t.Fatal("want one Kyverno policy and no ValidatingAdmissionPolicy or binding")
	}
	if r.Kyverno.GetAPIVersion() != "policies.kyverno.io/v1" || r.Kyverno.GetKind() != "ValidatingPolicy" || r.Kyverno.GetName() != "wxops-secrets" {
		t.Errorf("got %s %s %s", r.Kyverno.GetAPIVersion(), r.Kyverno.GetKind(), r.Kyverno.GetName())
	}
	if a := field(r.Kyverno, "spec", "validationActions").([]any); len(a) != 1 || a[0] != "Warn" {
		t.Errorf("validationActions = %v; want [Warn]", a)
	}
	if bg := field(r.Kyverno, "spec", "evaluation", "background", "enabled"); bg != false {
		t.Errorf("background = %v; want off — the policy reads request.userInfo", bg)
	}
	if f := field(r.Kyverno, "spec", "failurePolicy"); f != "Ignore" {
		t.Errorf("failurePolicy = %v; want Ignore for Warn", f)
	}
}

func TestOnKyvernoTheNamespaceSelectorMergesIntoThePolicyAndEnvGateKeepsItsOwn(t *testing.T) {
	spec := onKyverno(v1alpha1.XPolicySpecTemplateEnvGate)
	spec.PersonaRef = &v1alpha1.XPolicySpecPersonaRef{Name: ptr("prod")}
	spec.Environments = &[]string{"prod"}
	spec.NamespaceSelector = &v1alpha1.XPolicySpecNamespaceSelector{MatchLabels: &map[string]string{"team": "payment"}}
	sel := field(Render("gate", spec, personas, now).Kyverno, "spec", "matchConstraints", "namespaceSelector").(map[string]any)
	if sel["matchLabels"].(map[string]any)["team"] != "payment" {
		t.Errorf("selector = %v; want the user's team=payment", sel)
	}
	if e := sel["matchExpressions"].([]any)[0].(map[string]any); e["key"] != envLabel || e["operator"] != "In" {
		t.Errorf("selector = %v; want env-gate's own %s In [prod] kept", sel, envLabel)
	}
}

func TestOnKyvernoATemporaryExemptionIsCheckedAgainstKyvernosClock(t *testing.T) {
	spec := onKyverno(v1alpha1.XPolicySpecTemplateSecretGuard)
	spec.TemporaryExemptPersonaRef = &v1alpha1.XPolicySpecTemporaryExemptPersonaRef{Name: ptr("sre"), Until: ptr(now.Add(time.Hour))}
	r := Render("p", spec, personas, now)
	v := kyvernoValidations(r.Kyverno)[0]
	if !strings.Contains(v, "time.now() < timestamp('2026-12-03T13:00:00Z')") || !strings.Contains(v, "'acme:sre'") {
		t.Errorf("validation = %q; want the sre persona let past until 13:00 UTC", v)
	}
	conds, _, _ := unstructured.NestedSlice(r.Kyverno.Object, "spec", "matchConditions")
	for _, c := range conds {
		if c.(map[string]any)["name"] == "not-exempt" {
			t.Error("the temporary exemption must not be a match condition on kyverno: it would never expire")
		}
	}
}

func TestOwnerStampIsAMutatingPolicyThatOnlyFillsAMissingOwnerInTenantNamespaces(t *testing.T) {
	r := Render("stamp", onKyverno(v1alpha1.XPolicySpecTemplateOwnerStamp), personas, now)
	if r.Kyverno.GetKind() != "MutatingPolicy" {
		t.Fatalf("kind = %s; want MutatingPolicy", r.Kyverno.GetKind())
	}
	if l := field(r.Kyverno, "spec", "matchConstraints", "namespaceSelector", "matchLabels").(map[string]any); l[tenantLabel] != "true" {
		t.Errorf("namespaceSelector = %v; want tenant namespaces only", l)
	}
	var names []string
	conds, _, _ := unstructured.NestedSlice(r.Kyverno.Object, "spec", "matchConditions")
	for _, c := range conds {
		names = append(names, c.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "not-excluded,namespace-has-owner,object-has-no-owner" {
		t.Errorf("matchConditions = %v; want an explicit owner kept and every caller stamped", names)
	}
}

func TestSaGuardReadsTheNamespacesServiceAccountsAtAdmission(t *testing.T) {
	v := kyvernoValidations(Render("sa", onKyverno(v1alpha1.XPolicySpecTemplateSaGuard), personas, now).Kyverno)[0]
	if !strings.Contains(v, "resource.List('v1', 'serviceaccounts', request.namespace)") {
		t.Errorf("validation = %q; want it to list the namespace's ServiceAccounts", v)
	}
}

// Every Kyverno template's validation CEL compiles, with Kyverno's time and resource libraries declared.
func TestEveryKyvernoTemplatesCELCompiles(t *testing.T) {
	env, err := cel.NewEnv(
		cel.Variable("request", cel.DynType), cel.Variable("object", cel.DynType), cel.Variable("oldObject", cel.DynType),
		cel.Variable("namespaceObject", cel.DynType), cel.Variable("variables", cel.DynType), ext.Strings(),
		cel.Variable("time", cel.DynType), cel.Variable("resource", cel.DynType),
		cel.Function("now", cel.MemberOverload("time_now", []*cel.Type{cel.DynType}, cel.TimestampType)),
		cel.Function("List", cel.MemberOverload("resource_list", []*cel.Type{cel.DynType, cel.StringType, cel.StringType, cel.StringType}, cel.DynType)),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range []v1alpha1.XPolicySpecTemplate{
		v1alpha1.XPolicySpecTemplateOwnerSeal, v1alpha1.XPolicySpecTemplateSecretGuard, v1alpha1.XPolicySpecTemplateExecGuard, v1alpha1.XPolicySpecTemplateProtected,
		v1alpha1.XPolicySpecTemplateRbacGuard, v1alpha1.XPolicySpecTemplateNamespaceGuard, v1alpha1.XPolicySpecTemplateEnvGate, v1alpha1.XPolicySpecTemplateSaGuard,
		v1alpha1.XPolicySpecTemplateOwnerStamp,
	} {
		spec := onKyverno(tpl)
		spec.TemporaryExemptPersonaRef = &v1alpha1.XPolicySpecTemporaryExemptPersonaRef{Name: ptr("sre"), Until: ptr(now.Add(time.Hour))}
		if tpl == v1alpha1.XPolicySpecTemplateExecGuard || tpl == v1alpha1.XPolicySpecTemplateEnvGate {
			spec.PersonaRef, spec.Environments = &v1alpha1.XPolicySpecPersonaRef{Name: ptr("prod")}, &[]string{"prod"}
		}
		r := Render("p", spec, personas, now)
		var exprs []string
		for _, key := range []string{"matchConditions", "variables", "validations"} {
			items, _, _ := unstructured.NestedSlice(r.Kyverno.Object, "spec", key)
			for _, it := range items {
				m := it.(map[string]any)
				for _, k := range []string{"expression", "messageExpression"} {
					if e, ok := m[k].(string); ok && e != "" {
						exprs = append(exprs, e)
					}
				}
			}
		}
		for _, e := range exprs {
			if _, iss := env.Compile(e); iss.Err() != nil {
				t.Errorf("%s: %v\n  in: %s", tpl, iss.Err(), e)
			}
		}
	}
}

func TestOnKyvernoThePolicyIsReadyOnlyOnceKyvernoAcceptsIt(t *testing.T) {
	xr := `{"apiVersion":"wxops.cloud/v1alpha1","kind":"XPolicy","metadata":{"name":"secrets"},"spec":{"template":"secret-guard","engine":"kyverno","scmOrgs":["acme"]}}`
	req := newRequest(xr)
	f := &Function{log: logging.NewNopLogger(), now: func() time.Time { return now }}

	req.Observed.Resources["policy"] = &fnv1.Resource{Resource: resource.MustStructJSON(`{"apiVersion":"policies.kyverno.io/v1","kind":"ValidatingPolicy","metadata":{"name":"wxops-secrets"},"status":{"conditionStatus":{"ready":false}}}`)}
	rsp, _ := f.RunFunction(context.Background(), req)
	if _, ok := rsp.GetDesired().GetResources()["binding"]; ok {
		t.Error("kyverno composes no binding")
	}
	if status(rsp)["ready"] != false {
		t.Error("want not ready while Kyverno has not accepted the policy")
	}

	req.Observed.Resources["policy"] = &fnv1.Resource{Resource: resource.MustStructJSON(`{"apiVersion":"policies.kyverno.io/v1","kind":"ValidatingPolicy","metadata":{"name":"wxops-secrets"},"status":{"conditionStatus":{"ready":true}}}`)}
	rsp, _ = f.RunFunction(context.Background(), req)
	if status(rsp)["ready"] != true {
		t.Errorf("status = %v; want ready once Kyverno accepts it", status(rsp))
	}
}
