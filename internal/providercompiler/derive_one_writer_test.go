package providercompiler

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// oneWriterWidgetFields is a Widget with one hand-declared settable field and
// one derived one.
func oneWriterWidgetFields() []any {
	return []any{
		map[string]any{
			"structural_name": "name", "terraform_name": "name", "disposition": "managed",
			"attribute": map[string]any{"computed_optional_required": "required"},
		},
		derivedField("mode", nil),
		map[string]any{"structural_name": "port", "terraform_name": "port", "disposition": "omitted"},
		map[string]any{"structural_name": "key", "terraform_name": "key", "disposition": "omitted"},
		map[string]any{"structural_name": "hits", "terraform_name": "hits", "disposition": "omitted"},
		map[string]any{"structural_name": "half", "terraform_name": "half", "disposition": "omitted"},
		map[string]any{"structural_name": "refused", "terraform_name": "refused", "disposition": "omitted"},
		map[string]any{"structural_name": "dropped", "terraform_name": "dropped", "disposition": "omitted"},
		map[string]any{"structural_name": "endpoint", "terraform_name": "endpoint", "disposition": "omitted"},
		map[string]any{"structural_name": "links", "terraform_name": "links", "disposition": "omitted"},
	}
}

// oneWriterReleases carries both surfaces' facts on both releases:
// GlobalConfigNetwork's mdns_enabled_for, measured and with globalFacts, and
// Widget's writes.
func oneWriterReleases(globalFacts, widgetWrites map[string]any) []map[string]any {
	var releases []map[string]any
	for _, version := range []string{"10.6.109", "11.0.104"} {
		releases = append(releases, mdnsRelease(version, globalFacts, map[string]any{"Widget": widgetWrites}))
	}
	return releases
}

func compileWidget(t *testing.T, reports map[string][]byte, releases []map[string]any) (Result, error) {
	t.Helper()
	input := settabilityInput(t, ManagedResource, oneWriterWidgetFields(), releases...)
	input.MappingReports = reports
	return Compile(input)
}

// The incumbent's own compile is what records it as a writer, so these run
// the rule end to end: compile the Widget, hand its report to the global
// configuration's compile.
func TestOneWriterTargetMappedComputedOnlyElsewhereDoesNotConstrain(t *testing.T) {
	sideEffect := map[string]any{"side_effects": map[string]any{"mdns_enabled_for": "Widget.mode"}}
	for name, test := range map[string]struct {
		widgetWrites map[string]any
		wantShared   []sharedWrite
		wantGlobal   string
	}{
		// Nothing says the controller takes mode, so unifi_widget serves it
		// Computed-only and writes nothing the global field could clash with.
		"target computed-only": {map[string]any{}, nil, "computed_optional"},
		// The control: the same fact with mode settable on unifi_widget.
		"target settable": {
			map[string]any{"enums": map[string]any{"mode": map[string]any{"accepted": map[string]any{"ON": "ON"}}}},
			[]sharedWrite{{Field: "Widget.mode", Attribute: "mode"}},
			"computed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			releases := oneWriterReleases(sideEffect, test.widgetWrites)
			widget, err := compileWidget(t, nil, releases)
			if err != nil {
				t.Fatalf("Compile(widget) error = %v", err)
			}
			var widgetReport mappingReport
			if err := json.Unmarshal(widget.MappingReport, &widgetReport); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(widgetReport.SharedWrites, test.wantShared) {
				t.Errorf("widget shared_writes = %v, want %v", widgetReport.SharedWrites, test.wantShared)
			}
			attributes, report := compileGlobalConfigNetworkWith(t,
				map[string][]byte{"widget.mapping.json": widget.MappingReport}, releases...)
			if got := attributes["mdns_enabled_for"]["computed_optional_required"]; got != test.wantGlobal {
				t.Errorf("mdns_enabled_for computed_optional_required = %v, want %v", got, test.wantGlobal)
			}
			row, listed := mdnsRow(report)
			if test.wantGlobal == "computed" &&
				(!listed || row.Reason != reasonOneWriter || !slices.Equal(row.ManagedBy, []string{"unifi_widget.mode"})) {
				t.Errorf("computed_only row = %+v, want one_writer managed by unifi_widget.mode", row)
			}
		})
	}
}

// A surface's own earlier report says nothing about a second writer: a
// target on the same surface is the same resource writing it.
func TestOneWriterIgnoresTheSurfacesOwnReport(t *testing.T) {
	own := mustJSON(t, map[string]any{
		"resource":      "unifi_global_config_network",
		"shared_writes": []any{map[string]any{"field": "Network.mdns_enabled", "attribute": "x"}},
	})
	attributes, _ := compileGlobalConfigNetworkWith(t, map[string][]byte{"global_config_network.mapping.json": own},
		mdnsMeasuredWith("10.6.109", "side_effects", "Network.mdns_enabled"),
		mdnsMeasuredWith("11.0.104", "side_effects", "Network.mdns_enabled"))
	if got := attributes["mdns_enabled_for"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed_optional", got)
	}
}

// The compiler cannot take settability from a field the policy decides, so a
// hand-declared settable field whose write reaches a value another surface
// writes is refused rather than served as a second writer.
func TestOneWriterRefusesAHandDeclaredSecondWriter(t *testing.T) {
	global := mustJSON(t, map[string]any{
		"resource": "unifi_global_config_network",
		"shared_writes": []any{map[string]any{
			"field": "GlobalConfigNetwork.mdns_enabled_for", "attribute": "mdns_enabled_for",
		}},
	})
	reports := map[string][]byte{"global_config_network.mapping.json": global}
	_, err := compileWidget(t, reports, oneWriterReleases(nil,
		map[string]any{"side_effects": map[string]any{"name": "GlobalConfigNetwork.mdns_enabled_for"}}))
	if err == nil || !strings.Contains(err.Error(), "unifi_widget.name is declared settable") ||
		!strings.Contains(err.Error(), "unifi_global_config_network.mdns_enabled_for") {
		t.Fatalf("Compile() error = %v, want unifi_widget.name refused as a second writer", err)
	}

	// The control: "none", and a target no other surface writes, both compile.
	for _, value := range []string{"none", "GlobalConfigNetwork.igmp_snooping_for"} {
		if _, err := compileWidget(t, reports, oneWriterReleases(nil,
			map[string]any{"side_effects": map[string]any{"name": value}})); err != nil {
			t.Errorf("side_effects %q: Compile() error = %v", value, err)
		}
	}
}

func TestOneWriterRefusesAMalformedTarget(t *testing.T) {
	for _, value := range []string{"Network", "Network.", ".mdns_enabled", "Network.mdns_enabled,"} {
		_, err := Compile(globalConfigNetworkInput(t,
			mdnsMeasuredWith("10.6.109", "side_effects", value),
			mdnsMeasuredWith("11.0.104", "side_effects", "none")))
		if err == nil || !strings.Contains(err.Error(), "<Go type>.<wire field>") {
			t.Errorf("side_effects %q: Compile() error = %v, want the spelling refused", value, err)
		}
	}
}

// A target is matched to a surface by its type's name, so a type name the
// wire contract does not give any struct would match nothing and let a
// second writer through. The compile refuses it instead, naming the fact.
func TestOneWriterRefusesATargetOfAnUnknownType(t *testing.T) {
	_, err := Compile(globalConfigNetworkInput(t,
		mdnsMeasuredWith("10.6.109", "side_effects", "none"),
		mdnsMeasuredWith("11.0.104", "side_effects", "Network.mdns_enabled,NoSuchType.mdns_enabled")))
	for _, want := range []string{`"NoSuchType.mdns_enabled"`, "side_effects GlobalConfigNetwork.mdns_enabled_for on 11.0.104"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Compile() error = %v, want one naming %s", err, want)
		}
	}

	// The control: a known type whose field no surface maps has no
	// incumbent, so the field follows its evidence.
	attributes, _ := compileGlobalConfigNetworkWith(t, nil,
		mdnsMeasuredWith("10.6.109", "side_effects", "none"),
		mdnsMeasuredWith("11.0.104", "side_effects", "Network.no_surface_maps_this"))
	if got := attributes["mdns_enabled_for"]["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed_optional", got)
	}
}

// With no fact naming anything, as on the pinned SDK, an older wrapper that
// lists no types still compiles.
func TestOneWriterNeedsNoTypeListWithoutFacts(t *testing.T) {
	input := globalConfigNetworkInput(t)
	input.Behavior = testBehaviorReleasesWithTypes(t, nil,
		mdnsMeasuredWith("10.6.109", "mirrors", "none"), mdnsMeasuredWith("11.0.104", "mirrors", "none"))
	if _, err := Compile(input); err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
}

// settingsInput is a settings surface whose global_network section maps
// settings.GlobalNetwork's default_security_posture settable. schemaResource
// is the name the wire contract gives that struct, empty for none.
func settingsInput(t *testing.T, schemaResource string, behavior []byte) CompileInput {
	t.Helper()
	companion := map[string]any{
		"struct": "GlobalNetwork",
		"fields": []any{map[string]any{"name": "default_security_posture", "type": "string"}},
	}
	if schemaResource != "" {
		companion["schema_resource"] = schemaResource
	}
	settable := map[string]any{"computed_optional_required": "computed_optional"}
	return CompileInput{
		Bootstrap: mustJSON(t, map[string]any{
			"format_version": 1,
			"source": map[string]any{
				"repository": "github.com/jamesbraid/go-unifi", "commit": "c",
				"specification_sha256": testSpecificationDigest,
			},
			"resource": map[string]any{
				"name": "unifi_setting", "struct": "Usg", "schema_resource": "SettingUsg",
				"fields": []any{map[string]any{"name": "broadcast_ping", "type": "bool"}},
			},
			"companions": []any{companion},
		}),
		Policy: mustJSON(t, map[string]any{
			"format_version":              1,
			"surface_kind":                string(ManagedResource),
			"resource":                    "unifi_setting",
			"source_specification_sha256": testSpecificationDigest,
			"description":                 "",
			"fields": []any{map[string]any{
				"structural_name": "broadcast_ping", "terraform_name": "broadcast_ping",
				"disposition": "managed", "attribute": settable,
			}},
			"groupings": []any{map[string]any{
				"terraform_name": "global_network", "terraform_type": "single_nested", "attribute": settable,
				"members": []any{map[string]any{
					"structural_name": "default_security_posture", "structural_source": "GlobalNetwork",
					"terraform_name": "default_security_posture", "disposition": "managed", "attribute": settable,
				}},
			}},
			"provider_owned": []any{},
		}),
		Behavior: behavior,
	}
}

// postureMirrored is a release that measured the global configuration's
// default_security_posture and found it shares its value with the settings
// document's, spelled as go-unifi spells it.
func postureMirrored(version string) map[string]any {
	return map[string]any{"controller_version": version, "writes": map[string]any{
		"GlobalConfigNetwork": map[string]any{
			"enums": map[string]any{"default_security_posture": map[string]any{
				"accepted": map[string]any{"ALLOW_ALL": "ALLOW_ALL", "BLOCK_ALL": "BLOCK_ALL"},
			}},
			"mirrors": map[string]any{"default_security_posture": "SettingGlobalNetwork.default_security_posture"},
		},
	}}
}

// A settings target resolves only through the schema resource the wire
// contract gives the struct. With it, unifi_setting's global_network section
// is the incumbent; without it, the same fact is refused rather than matched
// to nothing.
func TestOneWriterResolvesASettingsTargetThroughItsSchemaResource(t *testing.T) {
	releases := []map[string]any{postureMirrored("10.6.109"), postureMirrored("11.0.104")}

	resolved := testBehaviorReleasesWithTypes(t, append([]string{"SettingGlobalNetwork"}, testSDKTypes...), releases...)
	setting, err := Compile(settingsInput(t, "SettingGlobalNetwork", resolved))
	if err != nil {
		t.Fatalf("Compile(setting) error = %v", err)
	}
	var settingReport mappingReport
	if err := json.Unmarshal(setting.MappingReport, &settingReport); err != nil {
		t.Fatal(err)
	}
	want := []sharedWrite{{
		Field: "SettingGlobalNetwork.default_security_posture", Attribute: "global_network.default_security_posture",
	}}
	if !slices.Equal(settingReport.SharedWrites, want) {
		t.Errorf("setting shared_writes = %v, want %v", settingReport.SharedWrites, want)
	}
	input := globalConfigNetworkInput(t)
	input.Behavior = resolved
	input.MappingReports = map[string][]byte{"setting.mapping.json": setting.MappingReport}
	result, err := Compile(input)
	if err != nil {
		t.Fatalf("Compile(global) error = %v", err)
	}
	if got := specAttributes(t, result.ProviderCodeSpec)["default_security_posture"]["computed_optional_required"]; got != "computed" {
		t.Errorf("default_security_posture computed_optional_required = %v, want computed", got)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	var row omittedMapping
	for _, candidate := range report.ComputedOnly {
		if candidate.StructuralName == "default_security_posture" {
			row = candidate
		}
	}
	if row.Reason != reasonOneWriter ||
		!slices.Equal(row.ManagedBy, []string{"unifi_setting.global_network.default_security_posture"}) {
		t.Errorf("computed_only row = %+v, want one_writer managed by unifi_setting.global_network.default_security_posture", row)
	}

	// The control, as on the pinned SDK: the contract names no type for
	// settings.GlobalNetwork, so the setting surface would key the field
	// GlobalNetwork.default_security_posture and nothing would match.
	unresolved := testBehaviorReleases(t, releases...)
	for name, input := range map[string]CompileInput{
		"setting": settingsInput(t, "", unresolved),
		"global":  globalConfigNetworkInputWith(t, nil, releases...),
	} {
		_, err := Compile(input)
		if err == nil || !strings.Contains(err.Error(), `"SettingGlobalNetwork.default_security_posture"`) ||
			!strings.Contains(err.Error(), "mirrors GlobalConfigNetwork.default_security_posture on 10.6.109") {
			t.Errorf("Compile(%s) error = %v, want the unresolvable target refused", name, err)
		}
	}
}
