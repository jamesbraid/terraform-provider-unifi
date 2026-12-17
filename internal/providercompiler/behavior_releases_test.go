package providercompiler

import (
	"strings"
	"testing"
)

// testBehaviorReleases builds the format 2 wrapper: one behaviour body per
// release, oldest first.
// testSDKTypes are the type names the test wrappers say go-unifi's wire
// contract describes.
var testSDKTypes = []string{
	"DNSRecord", "GlobalConfigNetwork", "Network", "SettingGadget", "SettingMdns", "SettingUsg", "Widget",
}

func testBehaviorReleases(t *testing.T, releases ...map[string]any) []byte {
	t.Helper()
	return testBehaviorReleasesWithTypes(t, testSDKTypes, releases...)
}

func testBehaviorReleasesWithTypes(t *testing.T, sdkTypes []string, releases ...map[string]any) []byte {
	t.Helper()
	entries := make([]map[string]any, 0, len(releases))
	for _, behavior := range releases {
		entries = append(entries, map[string]any{
			"release":  behavior["controller_version"],
			"artifact": "schemas/behavior.json",
			"sha256":   strings.Repeat("b", 64),
			"behavior": behavior,
		})
	}
	return mustJSON(t, map[string]any{
		"format_version": 2,
		"source": map[string]any{
			"repository":           "github.com/jamesbraid/go-unifi",
			"version":              "v1.116.0",
			"commit":               strings.Repeat("a", 40),
			"specification_sha256": strings.Repeat("a", 64),
		},
		"releases":  entries,
		"sdk_types": sdkTypes,
	})
}

// A wire one release requires on create is required in the schema even when
// the other release accepts a create without it: one configuration has to
// validate against both.
func TestCompileRequiresAWireAnyReleaseRequires(t *testing.T) {
	behavior := testBehaviorReleases(t,
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{
			"DNSRecord": map[string]any{"required_on_create": []string{"key"}},
		}},
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"DNSRecord": map[string]any{"required_on_create": []string{"key", "priority"}},
		}},
	)
	result, err := Compile(CompileInput{
		Bootstrap: dnsBootstrapWithLeadStruct(t, dnsFieldNames()),
		Policy:    testPolicy(t, dnsFieldNames(), testSpecificationDigest),
		Behavior:  behavior,
	})
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	for _, required := range []string{"name", "priority"} {
		if got := attributeRequiredness(t, result.ProviderCodeSpec, required); got != "required" {
			t.Errorf("attribute %q = %q, want required", required, got)
		}
	}
	if got := attributeRequiredness(t, result.ProviderCodeSpec, "ttl"); got != "optional" {
		t.Errorf("attribute ttl = %q, want optional: no release requires it", got)
	}
}

func natEmptyRelease(version string, inInterface map[string]any) map[string]any {
	return map[string]any{
		"controller_version": version,
		"writes":             map[string]any{"Nat": map[string]any{"update_path": "v2/api/site/{site}/nat/{id}"}},
		"empty":              map[string]any{"nat": map[string]any{"in_interface": inInterface}},
	}
}

// Releases that agree on a wire rule yield it once.
func TestBehaviorEmptySuppressedWiresAcceptsAgreeingReleases(t *testing.T) {
	rejectedClears := map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}
	behavior := testBehaviorReleases(t,
		natEmptyRelease("10.6.109", rejectedClears),
		natEmptyRelease("11.0.104", rejectedClears),
	)
	got, err := behaviorEmptySuppressedWires(behavior, ManagedResource, bootstrap{Resource: bootstrapSchema{Struct: "Nat"}})
	if err != nil {
		t.Fatalf("behaviorEmptySuppressedWires() error = %v", err)
	}
	if _, ok := got["in_interface"]; !ok || len(got) != 1 {
		t.Fatalf("suppressed = %v, want {in_interface}", got)
	}
}

// A wire rule only one release measures, or that the releases disagree on,
// would put on the wire something one of them was never measured to accept.
// The compiler refuses instead of picking a side.
func TestBehaviorEmptySuppressedWiresRefusesDisagreeingReleases(t *testing.T) {
	source := bootstrap{Resource: bootstrapSchema{Struct: "Nat"}}
	for name, newer := range map[string]map[string]any{
		"different verdict": natEmptyRelease("11.0.104", map[string]any{"empty": "EMPTY-CLEARS", "omit": "OMIT-KEEPS"}),
		"unmeasured":        {"controller_version": "11.0.104", "writes": map[string]any{"Nat": map[string]any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			behavior := testBehaviorReleases(t,
				natEmptyRelease("10.6.109", map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}),
				newer,
			)
			_, err := behaviorEmptySuppressedWires(behavior, ManagedResource, source)
			if err == nil || !strings.Contains(err.Error(), "10.6.109") || !strings.Contains(err.Error(), "11.0.104") {
				t.Fatalf("error = %v, want a refusal naming both releases", err)
			}
		})
	}
}

// A release that no longer serves the type has no say in its wire rules.
func TestBehaviorEmptySuppressedWiresSkipsAReleaseThatDoesNotServeTheType(t *testing.T) {
	behavior := testBehaviorReleases(t,
		natEmptyRelease("10.6.109", map[string]any{"empty": "EMPTY-REJECTED", "omit": "OMIT-CLEARS"}),
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"Nat": map[string]any{"not_served": "known-good create refused"},
		}},
	)
	got, err := behaviorEmptySuppressedWires(behavior, ManagedResource, bootstrap{Resource: bootstrapSchema{Struct: "Nat"}})
	if err != nil {
		t.Fatalf("behaviorEmptySuppressedWires() error = %v", err)
	}
	if _, ok := got["in_interface"]; !ok {
		t.Fatalf("suppressed = %v, want the serving release's rule", got)
	}
}

// The largest minimum across releases wins.
func TestBehaviorMinItemsTakesTheLargestAcrossReleases(t *testing.T) {
	sourceFields := map[string]bootstrapField{"ap_group_ids": {Name: "ap_group_ids", Type: "array<string>"}}
	behavior := testBehaviorReleases(t,
		map[string]any{"controller_version": "10.6.109", "writes": map[string]any{
			"WLAN": map[string]any{"min_items": map[string]any{"ap_group_ids": 2}},
		}},
		map[string]any{"controller_version": "11.0.104", "writes": map[string]any{
			"WLAN": map[string]any{"min_items": map[string]any{"ap_group_ids": 1}},
		}},
	)
	got, err := behaviorMinItems(behavior, ManagedResource, bootstrap{Resource: bootstrapSchema{Struct: "WLAN"}}, sourceFields)
	if err != nil {
		t.Fatalf("behaviorMinItems() error = %v", err)
	}
	if got["ap_group_ids"] != 2 {
		t.Fatalf("min items = %v, want ap_group_ids: 2", got)
	}
}

func TestDecodeBehaviorReleasesRefusesAnEmptyReleaseList(t *testing.T) {
	behavior := mustJSON(t, map[string]any{
		"format_version": 2,
		"source":         map[string]any{"repository": "r", "version": "v", "commit": "c", "specification_sha256": "s"},
		"releases":       []any{},
	})
	if _, err := decodeBehaviorReleases(behavior); err == nil {
		t.Fatal("decodeBehaviorReleases() accepted a format 2 wrapper with no releases")
	}
}
