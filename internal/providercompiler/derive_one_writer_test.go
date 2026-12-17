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
