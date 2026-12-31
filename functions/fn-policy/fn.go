package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	"google.golang.org/protobuf/types/known/durationpb"
	admissionv1 "k8s.io/api/admissionregistration/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// personasKey names the XPersonas this function asks Crossplane for: all of them, since any may map a team to an owner.
const personasKey = "personas"

// composed.From converts only registered types.
func init() { _ = admissionv1.AddToScheme(composed.Scheme) }

// Function composes an XPolicy's ValidatingAdmissionPolicy and binding, and writes its status.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
	now func() time.Time
}

// RunFunction reads the XPolicy and every XPersona, and returns the admission policy, its binding and the status.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)
	rsp.Requirements = &fnv1.Requirements{Resources: map[string]*fnv1.ResourceSelector{
		personasKey: {
			ApiVersion: "wxops.cloud/v1alpha1",
			Kind:       "XPersona",
			Match:      &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{}}},
		},
	}}

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed XPolicy"))
		return rsp, nil
	}
	var policy v1alpha1.XPolicy
	if err := convert(oxr.Resource.Object, &policy); err != nil || policy.Spec == nil || policy.Spec.Template == nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the XPolicy's spec"))
		return rsp, nil
	}

	required, err := request.GetRequiredResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the XPersonas"))
		return rsp, nil
	}
	personas := map[string]Persona{}
	for _, r := range required[personasKey] {
		var p v1alpha1.XPersona
		if err := convert(r.Resource.Object, &p); err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot read XPersona %s", r.Resource.GetName()))
			return rsp, nil
		}
		personas[r.Resource.GetName()] = personaOf(p)
	}

	now := time.Now
	if f.now != nil {
		now = f.now
	}
	out := Render(oxr.Resource.GetName(), *policy.Spec, personas, now())

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed admission policy"))
		return rsp, nil
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired resources"))
		return rsp, nil
	}
	toCompose := map[string]*composed.Unstructured{}
	if out.Kyverno != nil {
		toCompose["policy"] = &composed.Unstructured{Unstructured: *out.Kyverno}
	} else {
		for key, obj := range map[string]runtime.Object{"policy": out.Policy, "binding": out.Binding} {
			cd, err := composed.From(obj)
			if err != nil {
				response.Fatal(rsp, errors.Wrapf(err, "cannot compose the %s", key))
				return rsp, nil
			}
			toCompose[key] = cd
		}
	}
	created, ready := true, true
	for key, cd := range toCompose {
		r := resource.ReadyFalse
		if o, ok := observed[resource.Name(key)]; !ok {
			created, ready = false, false
		} else if out.Kyverno != nil && !kyvernoReady(o) {
			// Kyverno compiles the policy's CEL itself and reports the result in its status.
			ready = false
		} else {
			r = resource.ReadyTrue
		}
		desired[resource.Name(key)] = &resource.DesiredComposed{Resource: cd, Ready: r}
	}
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the admission policy"))
		return rsp, nil
	}

	status := map[string]any{"created": created, "ready": ready && len(out.Problems) == 0, "synced": len(out.Problems) == 0, "policyName": "wxops-" + oxr.Resource.GetName()}
	if len(out.Problems) > 0 {
		status["syncMessage"] = summary(out.Problems)
	}
	if out.ExemptUntil != nil {
		status["exemptUntil"] = out.ExemptUntil.UTC().Format(time.RFC3339)
		// On vap, render again when the exemption ends: the policy itself has no clock. Kyverno checks the time on every request.
		if d := out.ExemptUntil.Sub(now()); out.Kyverno == nil && d < response.DefaultTTL {
			rsp.GetMeta().Ttl = durationpb.New(max(d, time.Second))
		}
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired XPolicy"))
		return rsp, nil
	}
	dxr.Resource.Object["status"] = status
	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the XPolicy's status"))
		return rsp, nil
	}
	return rsp, nil
}

// personaOf reads what a policy needs from an XPersona: its members, its environments and its owner mapping. It reads the spec, never the status:
// Crossplane writes no status while one of the persona's bindings cannot be applied, and that must not change who is exempt.
func personaOf(x v1alpha1.XPersona) Persona {
	if x.Spec == nil {
		return Persona{}
	}
	p := Persona{Environments: deref(x.Spec.Environments)}
	if m := x.Spec.Members; m != nil {
		p.Groups = sortedUnique(deref(m.Teams), deref(m.Groups))
		p.Users = sortedUnique(deref(m.Users))
		for _, o := range deref(m.Owners) {
			p.Owners = append(p.Owners, [2]string{str(o.Team), str(o.Owner)})
		}
	}
	return p
}

// sortedUnique keeps a policy from changing when a persona's members are only reordered.
func sortedUnique(lists ...[]string) []string {
	all := slices.Concat(lists...)
	slices.Sort(all)
	return slices.Compact(all)
}

// summary is the first problem, and how many more there are.
func summary(problems []string) string {
	if len(problems) == 1 {
		return problems[0]
	}
	return fmt.Sprintf("%s (+%d more)", problems[0], len(problems)-1)
}

// convert copies one JSON-shaped value into another through JSON.
func convert(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// kyvernoReady reports whether Kyverno has accepted the policy: status.conditionStatus.ready.
func kyvernoReady(o resource.ObservedComposed) bool {
	ready, found, _ := unstructured.NestedBool(o.Resource.Object, "status", "conditionStatus", "ready")
	return found && ready
}
