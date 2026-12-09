package main

import (
	"context"
	"encoding/json"

	"github.com/crossplane/function-sdk-go/errors"
	"github.com/crossplane/function-sdk-go/logging"
	fnv1 "github.com/crossplane/function-sdk-go/proto/v1"
	"github.com/crossplane/function-sdk-go/request"
	"github.com/crossplane/function-sdk-go/resource"
	"github.com/crossplane/function-sdk-go/resource/composed"
	"github.com/crossplane/function-sdk-go/response"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"dev.crossplane.io/models/cloud/wxops/v1alpha1"
)

// namespacesKey names the tenant namespaces this function asks Crossplane for.
const namespacesKey = "tenant-namespaces"

// composed.From converts only registered types.
func init() { _ = rbacv1.AddToScheme(composed.Scheme) }

// Function composes an XPersona's RoleBindings and ClusterRoleBindings and writes its status.
type Function struct {
	fnv1.UnimplementedFunctionRunnerServiceServer

	log logging.Logger
}

// RunFunction reads the XPersona and the tenant namespaces, and returns the bindings and the status.
func (f *Function) RunFunction(_ context.Context, req *fnv1.RunFunctionRequest) (*fnv1.RunFunctionResponse, error) {
	rsp := response.To(req, response.DefaultTTL)

	// Crossplane fetches the tenant namespaces and calls again with them.
	rsp.Requirements = &fnv1.Requirements{Resources: map[string]*fnv1.ResourceSelector{
		namespacesKey: {
			ApiVersion: "v1",
			Kind:       "Namespace",
			Match:      &fnv1.ResourceSelector_MatchLabels{MatchLabels: &fnv1.MatchLabels{Labels: map[string]string{tenantLabel: "true"}}},
		},
	}}

	oxr, err := request.GetObservedCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed XPersona"))
		return rsp, nil
	}
	var persona v1alpha1.XPersona
	if err := convert(oxr.Resource.Object, &persona); err != nil || persona.Spec == nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the XPersona's spec"))
		return rsp, nil
	}

	required, err := request.GetRequiredResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot read the tenant namespaces"))
		return rsp, nil
	}
	var namespaces []Namespace
	for _, r := range required[namespacesKey] {
		namespaces = append(namespaces, Namespace{Name: r.Resource.GetName(), Owner: r.Resource.GetLabels()[ownerLabel]})
	}

	result := Resolve(oxr.Resource.GetName(), *persona.Spec, namespaces)

	observed, err := request.GetObservedComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the observed bindings"))
		return rsp, nil
	}
	desired, err := request.GetDesiredComposedResources(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired resources"))
		return rsp, nil
	}

	created := true
	statusBindings := make([]map[string]any, 0, len(result.Bindings))
	for _, b := range result.Bindings {
		var obj runtime.Object = b.RoleBinding
		entry := map[string]any{"kind": "RoleBinding"}
		if b.ClusterRoleBinding != nil {
			obj = b.ClusterRoleBinding
			entry = map[string]any{"kind": "ClusterRoleBinding", "name": b.ClusterRoleBinding.Name, "role": b.ClusterRoleBinding.RoleRef.Name}
		} else {
			entry["name"], entry["namespace"], entry["role"] = b.RoleBinding.Name, b.RoleBinding.Namespace, b.RoleBinding.RoleRef.Name
		}
		cd, err := composed.From(obj)
		if err != nil {
			response.Fatal(rsp, errors.Wrapf(err, "cannot compose %s", b.Key))
			return rsp, nil
		}
		// A binding has no status: it is ready as soon as it exists.
		ready := resource.ReadyFalse
		if _, ok := observed[resource.Name(b.Key)]; ok {
			ready = resource.ReadyTrue
		} else {
			created = false
		}
		desired[resource.Name(b.Key)] = &resource.DesiredComposed{Resource: cd, Ready: ready}
		statusBindings = append(statusBindings, entry)
	}
	if err := response.SetDesiredComposedResources(rsp, desired); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the bindings"))
		return rsp, nil
	}

	var subjects []map[string]any
	if err := convert(result.Subjects, &subjects); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot write the subjects"))
		return rsp, nil
	}
	dxr, err := request.GetDesiredCompositeResource(req)
	if err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot get the desired XPersona"))
		return rsp, nil
	}
	dxr.Resource.Object["status"] = map[string]any{
		"created": created, "ready": created, "synced": true,
		"subjects": toAny(subjects), "subjectCount": int64(len(subjects)),
		"bindings": toAny(statusBindings), "bindingCount": int64(len(statusBindings)),
	}
	if err := response.SetDesiredCompositeResource(rsp, dxr); err != nil {
		response.Fatal(rsp, errors.Wrap(err, "cannot set the XPersona's status"))
		return rsp, nil
	}
	return rsp, nil
}

// convert copies one JSON-shaped value into another through JSON.
func convert(in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func toAny(in []map[string]any) []any {
	out := make([]any, 0, len(in))
	for _, m := range in {
		out = append(out, m)
	}
	return out
}
