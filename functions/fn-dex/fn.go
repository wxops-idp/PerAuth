package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

const (
	connectionKey = "connection" // an XDexClient's, XDexConnector's or XDexStaticPassword's XDexConnection
	scmKey        = "scm"        // an XDexConnector's XScmConnection
	configKey     = "config"     // an XDexConnection's config ExternalSecret
)

// Function composes the four XDex* kinds: records in Dex's store, never Dex itself.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction reads the XR and what it references, and returns its records and status.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed XR"))
		return rsp, nil
	}
	obj := oxr.Resource.Object
	name := oxr.Resource.GetName()
	spec, _ := obj["spec"].(map[string]any)

	// Crossplane fetches what the XR references and calls again with it.
	reqs := map[string]*fnv1.ResourceSelector{}
	kind := oxr.Resource.GetKind()
	if kind == "XDexConnection" {
		c := ConnectionFrom(obj)
		reqs[configKey] = &fnv1.ResourceSelector{ApiVersion: "external-secrets.io/v1", Kind: "ExternalSecret", Namespace: &c.Namespace,
			Match: &fnv1.ResourceSelector_MatchName{MatchName: c.ConfigExternalSecret}}
	} else {
		reqs[connectionKey] = byName("XDexConnection", ref(spec, "connectionRef"))
		if kind == "XDexConnector" {
			reqs[scmKey] = byName("XScmConnection", ref(spec, "scmConnectionRef"))
		}
	}
	rsp.Requirements = &fnv1.Requirements{Resources: reqs}

	required, err := request.GetRequiredResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the referenced resources"))
		return rsp, nil
	}
	for key := range reqs {
		if _, fetched := required[key]; !fetched {
			return rsp, nil
		}
	}

	status := map[string]any{}
	var resources []Resource
	switch kind {
	case "XDexConnection":
		c := ConnectionFrom(obj)
		status["callbackURL"] = c.CallbackURL()
		status["created"] = true
		ready, msg := false, fmt.Sprintf("ExternalSecret %s/%s not found — is the dexidp chart installed?", c.Namespace, c.ConfigExternalSecret)
		if rs := required[configKey]; len(rs) == 1 {
			cond := conditionOf(rs[0].Resource.Object, "Ready")
			ready, msg = cond.Status == "True", "Dex's config does not render: "+cond.Message
			// Every connector's callback is built from spec.issuer; Dex refuses one that is not its own.
			if actual := issuerOf(rs[0].Resource.Object); actual != "" && actual != c.Issuer {
				ready, msg = false, fmt.Sprintf("Dex's issuer is %s, not spec.issuer %s — connectors would fail at login", actual, c.Issuer)
			}
		}
		status["ready"], status["synced"] = ready, ready
		if !ready {
			status["syncMessage"] = msg
		}
		return finish(rsp, req, nil, status)
	default:
		conns := required[connectionKey]
		if len(conns) != 1 {
			response.Fatal(rsp, errors.Errorf("XDexConnection %q not found", ref(spec, "connectionRef")))
			return rsp, nil
		}
		c := ConnectionFrom(conns[0].Resource.Object)
		switch kind {
		case "XDexClient":
			var s v1alpha1.XDexClientSpec
			if err := convert(spec, &s); err != nil {
				response.Fatal(rsp, errors.Wrap(err, "cannot read the XDexClient's spec"))
				return rsp, nil
			}
			r := Client(name, s, c)
			resources = r.Resources
			status["recordKey"], status["secretRef"] = r.RecordKey, map[string]any{"namespace": r.SecretRef.Namespace, "name": r.SecretRef.Name}
		case "XDexStaticPassword":
			var s v1alpha1.XDexStaticPasswordSpec
			if err := convert(spec, &s); err != nil {
				response.Fatal(rsp, errors.Wrap(err, "cannot read the XDexStaticPassword's spec"))
				return rsp, nil
			}
			r := StaticPassword(name, s, c)
			resources = r.Resources
			status["recordKey"], status["secretRef"] = r.RecordKey, map[string]any{"namespace": r.SecretRef.Namespace, "name": r.SecretRef.Name}
		case "XDexConnector":
			scms := required[scmKey]
			if len(scms) != 1 {
				response.Fatal(rsp, errors.Errorf("XScmConnection %q not found", ref(spec, "scmConnectionRef")))
				return rsp, nil
			}
			var s v1alpha1.XDexConnectorSpec
			if err := convert(spec, &s); err != nil {
				response.Fatal(rsp, errors.Wrap(err, "cannot read the XDexConnector's spec"))
				return rsp, nil
			}
			r := Connector(name, s, c, ScmFrom(scms[0].Resource.Object))
			resources = r.Resources
			status["recordKey"], status["teamCount"] = r.RecordKey, int64(r.TeamCount)
			if r.Reason != "" {
				status["syncMessage"] = r.Reason
			}
		default:
			response.Fatal(rsp, errors.Errorf("fn-dex does not compose %s", kind))
			return rsp, nil
		}
	}
	return finish(rsp, req, resources, status)
}

// finish sets the composed resources and their readiness, and the XR's status.
func finish(rsp *fnv1.RunFunctionResponse, req *fnv1.RunFunctionRequest, resources []Resource, status map[string]any) (*fnv1.RunFunctionResponse, error) {
	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed resources"))
		return rsp, nil
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired resources"))
		return rsp, nil
	}
	if _, set := status["ready"]; !set {
		created, ready, problem := true, len(resources) > 0, ""
		for _, r := range resources {
			o, ok := observed[resource.Name(r.Key)]
			rr := resource.ReadyFalse
			switch {
			case !ok:
				created, ready = false, false
			case r.Obj["apiVersion"] == "v1" || r.Obj["kind"] == "Password":
				rr = resource.ReadyTrue // a Secret or a generator is ready once it exists
			default:
				// External Secrets Operator reports one Ready condition; a failure carries its reason.
				cond := conditionOf(o.Resource.Object, "Ready")
				if cond.Status == "True" {
					rr = resource.ReadyTrue
				} else {
					ready = false
					if cond.Status == "False" && problem == "" {
						problem = fmt.Sprintf("%s %s: %s", r.Obj["kind"], o.Resource.GetName(), cond.Message)
					}
				}
			}
			desired[resource.Name(r.Key)] = &resource.DesiredComposed{Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{Object: r.Obj}}, Ready: rr}
		}
		status["created"], status["ready"], status["synced"] = created, ready, problem == "" && status["syncMessage"] == nil
		if problem != "" {
			status["syncMessage"] = problem
		}
	}
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the composed resources"))
		return rsp, nil
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired XR"))
		return rsp, nil
	}
	dxr.Resource.Object["status"] = status
	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the XR's status"))
		return rsp, nil
	}
	return rsp, nil
}

func byName(kind, name string) *fnv1.ResourceSelector {
	return &fnv1.ResourceSelector{ApiVersion: "wxops.cloud/v1alpha1", Kind: kind, Match: &fnv1.ResourceSelector_MatchName{MatchName: name}}
}

func ref(spec map[string]any, field string) string {
	r, _ := spec[field].(map[string]any)
	return str(r, "name", "")
}

var issuerRe = regexp.MustCompile(`"issuer":"([^"]*)"`)

// issuerOf finds the issuer the dexidp chart wrote into its config ExternalSecret's template, or "".
func issuerOf(es map[string]any) string {
	tmpl, _, _ := unstructured.NestedString(es, "spec", "target", "template", "data", "config.yaml")
	if m := issuerRe.FindStringSubmatch(tmpl); m != nil {
		return strings.TrimSuffix(m[1], "/")
	}
	return ""
}

// Condition is one status condition.
type Condition struct{ Status, Message string }

func conditionOf(obj map[string]any, typ string) Condition {
	conds, _, _ := unstructured.NestedSlice(obj, "status", "conditions")
	for _, c := range conds {
		if m, ok := c.(map[string]any); ok && m["type"] == typ {
			return Condition{Status: str(m, "status", ""), Message: str(m, "message", str(m, "reason", ""))}
		}
	}
	return Condition{}
}

// convert copies one JSON-shaped value into another through JSON.
func convert(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
