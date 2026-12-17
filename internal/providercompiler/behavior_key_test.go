package providercompiler

import (
	"encoding/json"
	"strings"
	"testing"
)

// leadSettingRelease measures probe_field, the settings lead's one field, by
// an accepted spelling filed under sdkType.
func leadSettingRelease(version, sdkType string) map[string]any {
	return map[string]any{
		"controller_version": version,
		"writes": map[string]any{
			sdkType: map[string]any{
				"enums": map[string]any{"probe_field": map[string]any{"accepted": map[string]any{"A": "A"}}},
			},
		},
	}
}

// go-unifi files settings.Usg's facts under SettingUsg, the schema resource
// its wire contract gives the struct. A derived lead field measured there is
// settable.
func TestCompileDerivesALeadSettingFromItsSchemaResource(t *testing.T) {
	result, err := Compile(storedSectionInput(t, derivedSectionMembers(),
		leadSettingRelease("10.6.109", "SettingUsg"), leadSettingRelease("11.1.61", "SettingUsg")))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	if got := specAttributes(t, result.ProviderCodeSpec)["probe_field"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("probe_field = %v, want computed_optional", got)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	for _, row := range report.ComputedOnly {
		if row.StructuralName == "probe_field" {
			t.Errorf("probe_field is computed_only (%s), want settable", row.Reason)
		}
	}
}

// The same evidence filed under the Go type name would never be read. That
// has to stop generation naming the struct, not serve the field read-only
// as unmeasured.
func TestCompileRefusesLeadFactsFiledUnderTheGoTypeName(t *testing.T) {
	_, err := Compile(storedSectionInput(t, derivedSectionMembers(),
		leadSettingRelease("10.6.109", "Usg"), leadSettingRelease("11.1.61", "Usg")))
	if err == nil {
		t.Fatal("Compile() succeeded, want the facts filed under Usg refused")
	}
	for _, want := range []string{"writes facts for Usg on 10.6.109", "names the struct SettingUsg"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Compile() error = %v, want it to contain %q", err, want)
		}
	}
}

// A section's facts filed under its Go type name are refused alike.
func TestCompileRefusesSectionFactsFiledUnderTheGoTypeName(t *testing.T) {
	release := map[string]any{"controller_version": "10.6.109"}
	behavior := testBehaviorReleasesWithTypes(t, []string{"SettingUsg", "SettingGlobalNetwork"}, release)
	var document behaviorDocument
	if err := json.Unmarshal(behavior, &document); err != nil {
		t.Fatal(err)
	}
	document.Releases[0].ReadOnly = map[string][]string{"GlobalNetwork": {"posture"}}
	input := storedSectionInput(t, derivedSectionMembers())
	input.Behavior = mustJSON(t, document)
	_, err := Compile(input)
	if err == nil || !strings.Contains(err.Error(), "read_only facts for GlobalNetwork on 10.6.109") {
		t.Errorf("Compile() error = %v, want the read_only facts filed under GlobalNetwork refused", err)
	}
}

// A struct the SDK publishes nothing for, under either name, is no
// measurement rather than a wrong name: it compiles, and a derived field
// reads as unmeasured.
func TestCompileServesAStructWithNoFactsAsUnmeasured(t *testing.T) {
	result, err := Compile(storedSectionInput(t, derivedSectionMembers(),
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{}}))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range report.ComputedOnly {
		if row.StructuralName == "probe_field" && row.Reason == reasonSettabilityUnmeasured {
			found = true
		}
	}
	if !found {
		t.Errorf("computed_only = %+v, want probe_field settability unmeasured", report.ComputedOnly)
	}
}

// A struct keyed by a name sdk_types lacks could match no fact at all.
func TestCompileRefusesAStructKeyedByAnUnknownName(t *testing.T) {
	input := storedSectionInput(t, derivedSectionMembers())
	input.Behavior = testBehaviorReleasesWithTypes(t, []string{"SettingGlobalNetwork"},
		leadSettingRelease("10.6.109", "SettingUsg"))
	_, err := Compile(input)
	if err == nil || !strings.Contains(err.Error(), "struct Usg is looked up in the behaviour artifact as SettingUsg") {
		t.Errorf("Compile() error = %v, want the unknown name refused", err)
	}
}
