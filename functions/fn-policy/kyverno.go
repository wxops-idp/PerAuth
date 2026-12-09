package main

import (
	"encoding/json"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const kyvernoAPIVersion = "policies.kyverno.io/v1"

// timedExemption lets `who` past every validation until `until`, checked against Kyverno's clock on each request.
type timedExemption struct {
	who   string
	until time.Time
}

// kyvernoValidating wraps a template as a Kyverno ValidatingPolicy: the same CEL, with the mode and the namespace scope inside the policy (Kyverno has
// no binding), and background scans off — these policies read request.userInfo, which a background scan does not have.
func kyvernoValidating(name string, labels map[string]string, spec admissionv1.ValidatingAdmissionPolicySpec, mode admissionv1.ValidationAction,
	userSelector *metav1.LabelSelector, timed *timedExemption) *unstructured.Unstructured {
	if timed != nil {
		for i, v := range spec.Validations {
			spec.Validations[i].Expression = "((" + timed.who + ") && time.now() < timestamp(" + quote(timed.until.UTC().Format(time.RFC3339)) + ")) || (" + v.Expression + ")"
		}
	}
	if spec.MatchConstraints != nil {
		spec.MatchConstraints.NamespaceSelector = mergeSelectors(spec.MatchConstraints.NamespaceSelector, userSelector)
	}
	body := toMap(spec)
	body["validationActions"] = []any{string(mode)}
	body["evaluation"] = map[string]any{"background": map[string]any{"enabled": false}}
	return kyvernoObject("ValidatingPolicy", name, labels, body)
}

// ownerStamp copies a tenant namespace's owner onto a namespaced object created or updated without one. Whoever writes it — a person, Argo CD,
// Crossplane — an explicit label is kept. It never refuses (failurePolicy Ignore): a missing label is caught by owner-seal.
func ownerStamp(name string, labels map[string]string, userSelector *metav1.LabelSelector) *unstructured.Unstructured {
	namespaced := admissionv1.NamespacedScope
	resourceRules := rules(op("CREATE", "UPDATE"), []string{"*"}, "*")
	resourceRules[0].Scope = &namespaced
	constraints := admissionv1.MatchResources{
		NamespaceSelector:    mergeSelectors(&metav1.LabelSelector{MatchLabels: map[string]string{tenantLabel: "true"}}, userSelector),
		ResourceRules:        resourceRules,
		ExcludeResourceRules: excludeRules(),
	}
	body := map[string]any{
		"failurePolicy":    "Ignore",
		"evaluation":       map[string]any{"background": map[string]any{"enabled": false}},
		"matchConstraints": toMap(constraints),
		"matchConditions": []any{
			toMap(notExcluded()),
			map[string]any{"name": "namespace-has-owner", "expression": "namespaceObject != null && has(namespaceObject.metadata.labels) && " + quote(ownerLabel) + " in namespaceObject.metadata.labels"},
			map[string]any{"name": "object-has-no-owner", "expression": "!(has(object.metadata.labels) && " + quote(ownerLabel) + " in object.metadata.labels)"},
		},
		"mutations": []any{map[string]any{
			"patchType": "ApplyConfiguration",
			"applyConfiguration": map[string]any{
				"expression": "Object{metadata: Object.metadata{labels: {" + quote(ownerLabel) + ": namespaceObject.metadata.labels[" + quote(ownerLabel) + "]}}}",
			},
		}},
	}
	return kyvernoObject("MutatingPolicy", name, labels, body)
}

// saGuard: a workload runs as `default` or as a ServiceAccount one of the caller's teams owns. It lists the namespace's ServiceAccounts at
// admission with Kyverno's resource library — which is why it is a Kyverno template.
func saGuard(orgs []string, personas map[string]Persona) admissionv1.ValidatingAdmissionPolicySpec {
	return admissionv1.ValidatingAdmissionPolicySpec{
		MatchConstraints: &admissionv1.MatchResources{ResourceRules: append(append(
			rules(op("CREATE", "UPDATE"), []string{""}, "pods"),
			rules(op("CREATE", "UPDATE"), []string{"apps"}, "deployments", "statefulsets", "daemonsets", "replicasets")...),
			rules(op("CREATE", "UPDATE"), []string{"batch"}, "jobs", "cronjobs")...)},
		Variables: []admissionv1.Variable{
			teamsVar(orgs, personas),
			{Name: "podSpec", Expression: "object.kind == 'Pod' ? object.spec : object.kind == 'CronJob' ? object.spec.jobTemplate.spec.template.spec : object.spec.template.spec"},
			{Name: "serviceAccount", Expression: "has(variables.podSpec.serviceAccountName) && variables.podSpec.serviceAccountName != '' ? variables.podSpec.serviceAccountName : " +
				"has(variables.podSpec.serviceAccount) && variables.podSpec.serviceAccount != '' ? variables.podSpec.serviceAccount : 'default'"},
		},
		Validations: []admissionv1.Validation{{
			Expression: "variables.serviceAccount == 'default' || dyn(resource.List('v1', 'serviceaccounts', request.namespace).items).exists(s, " +
				"s.metadata.name == variables.serviceAccount && has(s.metadata.labels) && " + quote(ownerLabel) + " in s.metadata.labels && s.metadata.labels[" +
				quote(ownerLabel) + "] in variables.teams)",
			MessageExpression: "'" + messagePrefix + "ServiceAccount ' + variables.serviceAccount + ' is not owned by one of your teams [' + variables.teams.join(', ') + '] — run as default or your own'",
		}},
	}
}

// mergeSelectors adds the user's selector to a template's own: the template's labels win, and both sets of expressions apply.
func mergeSelectors(own, user *metav1.LabelSelector) *metav1.LabelSelector {
	if user == nil {
		return own
	}
	if own == nil {
		return user
	}
	out := own.DeepCopy()
	for k, v := range user.MatchLabels {
		if _, taken := out.MatchLabels[k]; !taken {
			if out.MatchLabels == nil {
				out.MatchLabels = map[string]string{}
			}
			out.MatchLabels[k] = v
		}
	}
	out.MatchExpressions = append(out.MatchExpressions, user.MatchExpressions...)
	return out
}

func kyvernoObject(kind, name string, labels map[string]string, spec map[string]any) *unstructured.Unstructured {
	l := map[string]any{}
	for k, v := range labels {
		l[k] = v
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": kyvernoAPIVersion,
		"kind":       kind,
		"metadata":   map[string]any{"name": name, "labels": l},
		"spec":       spec,
	}}
}

// toMap turns a typed API value into the plain map an unstructured object holds.
func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}
