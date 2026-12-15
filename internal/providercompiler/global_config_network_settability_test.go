package providercompiler

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// unifi_global_config_network derives every attribute's settability, and the
// pinned SDK publishes no write evidence for GlobalConfigNetwork, so today
// each is Computed-only. These compile the committed policy and bootstrap
// against synthetic behaviour to show what a later SDK's measurements do
// without a provider change.

func globalConfigNetworkInput(t *testing.T, releases ...map[string]any) CompileInput {
	t.Helper()
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	return CompileInput{
		Bootstrap: read("../../provider-codegen/bootstrap/go-unifi-v1.103.0-global-config-network.json"),
		Policy:    read("../../provider-codegen/policy/global_config_network.json"),
		Behavior:  testBehaviorReleases(t, releases...),
	}
}

// mdnsMeasured is a release whose record run stored and read back every
// spelling of mdns_enabled_for, the shape go-unifi's measurement publishes.
func mdnsMeasured(version string) map[string]any {
	return map[string]any{
		"controller_version": version,
		"writes": map[string]any{"GlobalConfigNetwork": map[string]any{
			"enums": map[string]any{"mdns_enabled_for": map[string]any{
				"accepted": map[string]any{"all": "all", "some": "some", "none": "none"},
			}},
		}},
	}
}

func unmeasured(version string) map[string]any {
	return map[string]any{"controller_version": version, "writes": map[string]any{}}
}

func compileGlobalConfigNetwork(t *testing.T, releases ...map[string]any) (map[string]map[string]any, []string) {
	t.Helper()
	result, err := Compile(globalConfigNetworkInput(t, releases...))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	var report mappingReport
	if err := json.Unmarshal(result.MappingReport, &report); err != nil {
		t.Fatal(err)
	}
	var computedOnly []string
	for _, row := range report.ComputedOnly {
		computedOnly = append(computedOnly, row.StructuralName)
	}
	return specAttributes(t, result.ProviderCodeSpec), computedOnly
}

func TestGlobalConfigNetworkMdnsBecomesSettableWithEvidence(t *testing.T) {
	attributes, computedOnly := compileGlobalConfigNetwork(t,
		mdnsMeasured("10.6.109"), mdnsMeasured("11.0.104"))

	mdns := attributes["mdns_enabled_for"]
	if mdns == nil {
		t.Fatal("specification carries no mdns_enabled_for")
	}
	if got := mdns["computed_optional_required"]; got != "computed_optional" {
		t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed_optional", got)
	}
	if got := planModifierDefinitions(mdns); !slices.Equal(got,
		[]string{"stringplanmodifier.UseNonNullStateForUnknown()"}) {
		t.Errorf("mdns_enabled_for plan_modifiers = %v, want it to keep its prior value", got)
	}
	if description, _ := mdns["description"].(string); strings.Contains(description, settabilityUnmeasuredNote) {
		t.Errorf("mdns_enabled_for still says it is read-only: %q", description)
	}
	if slices.Contains(computedOnly, "mdns_enabled_for") {
		t.Errorf("computed_only still lists mdns_enabled_for: %v", computedOnly)
	}

	// Evidence for one field says nothing about its neighbour.
	if got := attributes["mdns_enabled_for_network_ids"]["computed_optional_required"]; got != "computed" {
		t.Errorf("mdns_enabled_for_network_ids computed_optional_required = %v, want computed", got)
	}
	if !slices.Contains(computedOnly, "mdns_enabled_for_network_ids") {
		t.Errorf("computed_only = %v, want mdns_enabled_for_network_ids listed", computedOnly)
	}
}

// One configuration has to work against every release the SDK serves, so
// evidence on one release alone leaves the field read-only. Without this the
// test above could pass on a compiler that ignored the release rule.
func TestGlobalConfigNetworkMdnsStaysReadOnlyWithoutEvidenceEverywhere(t *testing.T) {
	for name, releases := range map[string][]map[string]any{
		"no release measured":  {unmeasured("10.6.109"), unmeasured("11.0.104")},
		"one release measured": {unmeasured("10.6.109"), mdnsMeasured("11.0.104")},
	} {
		t.Run(name, func(t *testing.T) {
			attributes, computedOnly := compileGlobalConfigNetwork(t, releases...)
			mdns := attributes["mdns_enabled_for"]
			if got := mdns["computed_optional_required"]; got != "computed" {
				t.Errorf("mdns_enabled_for computed_optional_required = %v, want computed", got)
			}
			if description, _ := mdns["description"].(string); !strings.HasSuffix(description, settabilityUnmeasuredNote) {
				t.Errorf("mdns_enabled_for description %q does not say why it is read-only", description)
			}
			if !slices.Contains(computedOnly, "mdns_enabled_for") {
				t.Errorf("computed_only = %v, want mdns_enabled_for listed", computedOnly)
			}
		})
	}
}
