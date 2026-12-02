package providercompiler

import (
	"encoding/json"
	"strings"
	"testing"
)

func createOnly(t *testing.T, attributeType, definition string) map[string]any {
	t.Helper()
	out, err := deriveCreateOnlyDefaults("unifi_probe", []codeAttribute{{
		Name: "probe", Type: attributeType, Definition: json.RawMessage(definition),
	}})
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out[0].Definition, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func modifierTexts(definition map[string]any) []string {
	var texts []string
	modifiers, _ := definition["plan_modifiers"].([]any)
	for _, modifier := range modifiers {
		custom, _ := modifier.(map[string]any)["custom"].(map[string]any)
		text, _ := custom["schema_definition"].(string)
		texts = append(texts, text)
	}
	return texts
}

func TestCreateOnlyDefaultReplacesEachStaticForm(t *testing.T) {
	for attributeType, testCase := range map[string]struct{ definition, want string }{
		"bool":   {`{"computed_optional_required":"computed_optional","default":{"static":true}}`, "createdefault.Bool(true)"},
		"string": {`{"computed_optional_required":"computed_optional","default":{"static":"switch"}}`, `createdefault.String("switch")`},
		"int64":  {`{"computed_optional_required":"computed_optional","default":{"static":4}}`, "createdefault.Int64(4)"},
		"set": {
			`{"computed_optional_required":"computed_optional","default":{"custom":{"imports":[{"path":"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"}],"schema_definition":"setdefault.StaticValue(x)"}}}`,
			"createdefault.Set(x)",
		},
	} {
		got := createOnly(t, attributeType, testCase.definition)
		if _, still := got["default"]; still {
			t.Errorf("%s: the schema default survived", attributeType)
		}
		if texts := modifierTexts(got); len(texts) != 1 || texts[0] != testCase.want {
			t.Errorf("%s: modifiers = %q, want [%q]", attributeType, texts, testCase.want)
		}
		raw, _ := json.Marshal(got)
		if strings.Contains(string(raw), "setdefault") {
			t.Errorf("%s: the replaced default's import survived: %s", attributeType, raw)
		}
	}
}

func TestCreateOnlyDefaultDropsTheUseStateForUnknownItSubsumes(t *testing.T) {
	for _, keep := range []string{"UseStateForUnknown()", "UseNonNullStateForUnknown()"} {
		got := createOnly(t, "bool", `{"computed_optional_required":"computed_optional","default":{"static":false},
			"plan_modifiers":[{"custom":{"schema_definition":"boolplanmodifier.`+keep+`"}},
			                  {"custom":{"schema_definition":"boolplanmodifier.RequiresReplace()"}}]}`)
		texts := modifierTexts(got)
		if len(texts) != 2 || texts[0] != "boolplanmodifier.RequiresReplace()" || texts[1] != "createdefault.Bool(false)" {
			t.Errorf("%s: modifiers = %q", keep, texts)
		}
	}
}

func TestCreateOnlyDefaultReachesNestedMembers(t *testing.T) {
	got := createOnly(t, "single_nested", `{"computed_optional_required":"computed_optional","attributes":[
		{"name":"enabled","bool":{"computed_optional_required":"computed_optional","default":{"static":true}}}]}`)
	members, _ := got["attributes"].([]any)
	inner, _ := members[0].(map[string]any)["bool"].(map[string]any)
	if texts := modifierTexts(inner); len(texts) != 1 || texts[0] != "createdefault.Bool(true)" {
		t.Errorf("nested modifiers = %q", texts)
	}
}

func TestCreateOnlyDefaultLeavesOtherAttributesAlone(t *testing.T) {
	// Optional without Computed: a schema Default needs Computed, so this
	// shape is the generator's to refuse, not this pass's to rewrite.
	got := createOnly(t, "bool", `{"computed_optional_required":"optional","default":{"static":true}}`)
	if _, still := got["default"]; !still {
		t.Error("a default on a non-computed attribute was rewritten")
	}
}

func TestCreateOnlyDefaultRefusesAnUnknownForm(t *testing.T) {
	_, err := deriveCreateOnlyDefaults("unifi_probe", []codeAttribute{{
		Name: "probe", Type: "map",
		Definition: json.RawMessage(`{"computed_optional_required":"computed_optional","default":{"custom":{"schema_definition":"mapdefault.StaticValue(x)"}}}`),
	}})
	if err == nil {
		t.Fatal("a default with no create-only form was passed through")
	}
}
