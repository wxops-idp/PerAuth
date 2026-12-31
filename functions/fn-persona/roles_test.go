package main

import (
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"sigs.k8s.io/yaml"
)

// docs splits a multi-document YAML file into maps.
func docs(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, d := range strings.Split(string(b), "\n---\n") {
		var m map[string]any
		if err := yaml.Unmarshal([]byte(d), &m); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if m != nil {
			out = append(out, m)
		}
	}
	return out
}

func sortedStrings(in []any) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, v.(string))
	}
	sort.Strings(out)
	return out
}

func TestEveryRoleAPersonaMayBindIsDefinedAndBindableByCrossplaneOnly(t *testing.T) {
	xrd := docs(t, "../../apis/xpersonas/definition.yaml")[0]
	enum := xrd["spec"].(map[string]any)["versions"].([]any)[0].(map[string]any)["schema"].(map[string]any)["openAPIV3Schema"].(map[string]any)
	enum = enum["properties"].(map[string]any)["spec"].(map[string]any)["properties"].(map[string]any)["bindings"].(map[string]any)["items"].(map[string]any)
	roles := sortedStrings(enum["properties"].(map[string]any)["role"].(map[string]any)["enum"].([]any))

	var defined []string
	for _, d := range docs(t, "../../deploy/roles.yaml") {
		if _, agg := d["aggregationRule"]; agg {
			defined = append(defined, d["metadata"].(map[string]any)["name"].(string))
		}
	}
	sort.Strings(defined)

	var bindable []string
	for _, r := range docs(t, "../../deploy/crossplane.yaml")[0]["rules"].([]any) {
		rule := r.(map[string]any)
		if strings.Contains(strings.Join(sortedStrings(rule["verbs"].([]any)), ","), "bind") {
			bindable = sortedStrings(rule["resourceNames"].([]any))
		}
	}

	if diff := cmp.Diff(roles, defined); diff != "" {
		t.Errorf("roles in the XRD vs defined in deploy/roles.yaml -xrd +deploy:\n%s", diff)
	}
	if diff := cmp.Diff(roles, bindable); diff != "" {
		t.Errorf("roles in the XRD vs bindable by Crossplane -xrd +bindable:\n%s", diff)
	}
}

func TestNoPieceGrantsScaleWhichTheProtectedGuardrailCannotSee(t *testing.T) {
	for _, d := range docs(t, "../../deploy/roles.yaml") {
		rules, _ := d["rules"].([]any)
		for _, r := range rules {
			for _, res := range sortedStrings(r.(map[string]any)["resources"].([]any)) {
				if strings.HasSuffix(res, "/scale") {
					t.Errorf("%v grants %s", d["metadata"].(map[string]any)["name"], res)
				}
			}
		}
	}
}
