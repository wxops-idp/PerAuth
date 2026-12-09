package main

import (
	"context"
	"encoding/json"
	"fmt"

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

// Function composes an XScmConnection's read-only discovery Workspaces and reports the teams they find.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction reads the XScmConnection and its Workspaces, and returns the Workspaces and the status.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed XScmConnection"))
		return rsp, nil
	}
	var conn v1alpha1.XScmConnection
	if err := convert(oxr.Resource.Object, &conn); err != nil || conn.Spec == nil || conn.Spec.Vendor == nil || conn.Spec.Discovery == nil || conn.Spec.Credentials == nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the XScmConnection's spec"))
		return rsp, nil
	}

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed Workspaces"))
		return rsp, nil
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired resources"))
		return rsp, nil
	}

	created, ready := true, true
	var problems []string
	orgs := []any{}
	teamCount := 0
	for _, w := range Workspaces(oxr.Resource.GetName(), *conn.Spec) {
		var obj map[string]any
		if err := convert(w.Obj, &obj); err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot compose %s", w.Key))
			return rsp, nil
		}
		r := resource.ReadyFalse
		o, ok := observed[resource.Name(w.Key)]
		switch {
		case !ok:
			created, ready = false, false
		case condition(o, "Synced") == "False":
			// A failed read keeps Ready=True from an earlier success, so Synced decides.
			ready = false
			problems = append(problems, fmt.Sprintf("%s: %s", w.Org, conditionMessage(o, "Synced")))
		case condition(o, "Ready") != "True":
			ready = false
		default:
			r = resource.ReadyTrue
		}
		desired[resource.Name(w.Key)] = &resource.DesiredComposed{Resource: &composed.Unstructured{Unstructured: unstructured.Unstructured{Object: obj}}, Ready: r}

		if ok {
			outputs, _, _ := unstructured.NestedMap(o.Resource.Object, "status", "atProvider", "outputs")
			if s, found := OrgFromOutputs(w.Org, outputs); found {
				teamCount += s.TeamCount
				var m map[string]any
				_ = convert(s, &m)
				orgs = append(orgs, m)
			}
		}
	}
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the Workspaces"))
		return rsp, nil
	}

	status := map[string]any{"created": created, "ready": ready, "synced": len(problems) == 0, "orgs": orgs, "teamCount": int64(teamCount)}
	if len(problems) > 0 {
		status["syncMessage"] = summary(problems)
	}
	if o := conn.Spec.Oauth; o != nil && o.SecretRef != nil {
		status["oauthSecretRef"] = map[string]any{"namespace": *o.SecretRef.Namespace, "name": *o.SecretRef.Name}
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired XScmConnection"))
		return rsp, nil
	}
	dxr.Resource.Object["status"] = status
	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the XScmConnection's status"))
		return rsp, nil
	}
	return rsp, nil
}

// condition returns an observed resource's condition status: "True", "False", or "" when absent.
func condition(o resource.ObservedComposed, typ string) string {
	conds, _, _ := unstructured.NestedSlice(o.Resource.Object, "status", "conditions")
	for _, c := range conds {
		if m, ok := c.(map[string]any); ok && m["type"] == typ {
			s, _ := m["status"].(string)
			return s
		}
	}
	return ""
}

func conditionMessage(o resource.ObservedComposed, typ string) string {
	conds, _, _ := unstructured.NestedSlice(o.Resource.Object, "status", "conditions")
	for _, c := range conds {
		if m, ok := c.(map[string]any); ok && m["type"] == typ {
			if msg, _ := m["message"].(string); msg != "" {
				return msg
			}
			r, _ := m["reason"].(string)
			return r
		}
	}
	return "not synced"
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
