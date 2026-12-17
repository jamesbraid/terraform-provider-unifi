package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
)

// unifi_global_config_network's fields may store the same controller value
// as unifi_setting's sections or unifi_network's fields. The compiler keeps a
// field Computed-only while its write would change a value another resource
// writes, but it can only do that for fields go-unifi has published
// side_effects for. Until the pinned SDK publishes them for
// GlobalConfigNetwork on every serving release, a regeneration that made one
// of these settable could give one value two writers, so every attribute
// stays Computed-only. Once the fact is published the compiler's rule
// governs, and this checks its outcome from the committed bytes: each
// settable field is one the fact covers, and no value it reaches is written
// by an attribute another mapping report records. A go generate pass that
// compiled this surface before the other writer's report had changed fails
// here until the next pass settles it.

// globalConfigNetworkFacts is what go-unifi publishes about where a write of
// each GlobalConfigNetwork field lands.
type globalConfigNetworkFacts struct {
	// covered lists, per release serving the type, the fields its
	// side_effects cover.
	covered map[string][]string
	// targets unions, per field, what mirrors and side_effects name on any
	// serving release, "none" dropped.
	targets map[string][]string
	// published is set when every serving release carries side_effects.
	published bool
}

// globalConfigNetworkSideEffects reads the behaviour wrapper sdk-bootstrap
// writes.
func globalConfigNetworkSideEffects(wrapper []byte) (globalConfigNetworkFacts, error) {
	var document struct {
		Releases []struct {
			Release  string `json:"release"`
			Behavior struct {
				Writes map[string]struct {
					NotServed   string            `json:"not_served"`
					Mirrors     map[string]string `json:"mirrors"`
					SideEffects map[string]string `json:"side_effects"`
				} `json:"writes"`
			} `json:"behavior"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(wrapper, &document); err != nil {
		return globalConfigNetworkFacts{}, err
	}
	if len(document.Releases) == 0 {
		return globalConfigNetworkFacts{}, fmt.Errorf("the behaviour wrapper carries no releases")
	}
	facts := globalConfigNetworkFacts{covered: map[string][]string{}, targets: map[string][]string{}, published: true}
	for _, release := range document.Releases {
		writes, measured := release.Behavior.Writes["GlobalConfigNetwork"]
		if measured && writes.NotServed != "" {
			continue
		}
		if len(writes.SideEffects) == 0 {
			facts.published = false
		}
		for field := range writes.SideEffects {
			facts.covered[release.Release] = append(facts.covered[release.Release], field)
		}
		for _, family := range []map[string]string{writes.Mirrors, writes.SideEffects} {
			for field, value := range family {
				if value == "none" {
					continue
				}
				for _, target := range strings.Split(value, ",") {
					if target = strings.TrimSpace(target); !slices.Contains(facts.targets[field], target) {
						facts.targets[field] = append(facts.targets[field], target)
					}
				}
			}
		}
	}
	facts.published = facts.published && len(facts.covered) > 0
	return facts, nil
}

// otherWriters reads every committed mapping report's shared_writes but
// unifi_global_config_network's own, keyed by the value written.
func otherWriters(t *testing.T) map[string][]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "provider-codegen", "generated", "*.mapping.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no mapping reports found (%v)", err)
	}
	writers := map[string][]string{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var report struct {
			Resource     string `json:"resource"`
			SharedWrites []struct {
				Field     string `json:"field"`
				Attribute string `json:"attribute"`
			} `json:"shared_writes"`
		}
		if err := json.Unmarshal(raw, &report); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if report.Resource == "unifi_global_config_network" {
			continue
		}
		for _, write := range report.SharedWrites {
			writers[write.Field] = append(writers[write.Field], report.Resource+"."+write.Attribute)
		}
	}
	return writers
}

// globalConfigNetworkWriterFindings is the guard: settable names the
// attributes served settable, by wire field.
func globalConfigNetworkWriterFindings(settable []string, facts globalConfigNetworkFacts, writers map[string][]string) []string {
	var findings []string
	for _, field := range settable {
		if !facts.published {
			findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s became settable, but go-unifi "+
				"has not published side_effects for GlobalConfigNetwork on every serving release, so nothing "+
				"shows another resource does not write the same value", field))
			continue
		}
		for _, target := range facts.targets[field] {
			if len(writers[target]) > 0 {
				findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s is settable, but writing "+
					"it also changes %s, which %s writes", field, target, strings.Join(writers[target], ", ")))
			}
		}
		releases := make([]string, 0, len(facts.covered))
		for release := range facts.covered {
			releases = append(releases, release)
		}
		sort.Strings(releases)
		for _, release := range releases {
			if !slices.Contains(facts.covered[release], field) {
				findings = append(findings, fmt.Sprintf("unifi_global_config_network.%s is settable, but "+
					"go-unifi publishes no side_effects for it on %s", field, release))
			}
		}
	}
	return findings
}

func TestGlobalConfigNetworkHasOneWriterPerValue(t *testing.T) {
	wrapper, err := os.ReadFile(filepath.Join("..", "provider-codegen", "bootstrap", "behavior.json"))
	if err != nil {
		t.Fatal(err)
	}
	facts, err := globalConfigNetworkSideEffects(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	var mapping struct {
		Fields []struct {
			StructuralName string `json:"structural_name"`
			TerraformName  string `json:"terraform_name"`
		} `json:"fields"`
	}
	report, err := os.ReadFile(filepath.Join("..", "provider-codegen", "generated", "global_config_network.mapping.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(report, &mapping); err != nil {
		t.Fatal(err)
	}
	wires := map[string]string{}
	for _, field := range mapping.Fields {
		wires[field.TerraformName] = field.StructuralName
	}

	resp := &fwresource.SchemaResponse{}
	newGlobalConfigNetworkKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	providerOwned := map[string]bool{"id": true, "site": true, "timeouts": true}
	checked := 0
	var settable []string
	for name, attr := range resp.Schema.Attributes {
		if providerOwned[name] {
			continue
		}
		checked++
		if attr.IsOptional() || attr.IsRequired() {
			wire, mapped := wires[name]
			if !mapped {
				t.Errorf("unifi_global_config_network.%s is settable but its mapping report does not map it", name)
				continue
			}
			settable = append(settable, wire)
		}
	}
	if checked == 0 {
		t.Fatal("unifi_global_config_network has no derived attributes; this test checked nothing")
	}
	sort.Strings(settable)
	for _, finding := range globalConfigNetworkWriterFindings(settable, facts, otherWriters(t)) {
		t.Error(finding)
	}
	t.Logf("side_effects published: %v; %d attributes checked, %d settable", facts.published, checked, len(settable))
}

// The guard must be shown firing, or one that never fires looks the same as
// one that holds.
func TestGlobalConfigNetworkWriterGuardFires(t *testing.T) {
	both := map[string][]string{"10.6.109": {"mdns_enabled_for"}, "11.0.104": {"mdns_enabled_for"}}
	published := globalConfigNetworkFacts{covered: both, published: true}
	reaching := globalConfigNetworkFacts{
		covered: both, published: true,
		targets: map[string][]string{"mdns_enabled_for": {"Network.mdns_enabled"}},
	}
	written := map[string][]string{"Network.mdns_enabled": {"unifi_network.multicast_dns"}}
	tests := map[string]struct {
		settable []string
		facts    globalConfigNetworkFacts
		writers  map[string][]string
		want     string
	}{
		"settable before the fact":  {[]string{"mdns_enabled_for"}, globalConfigNetworkFacts{}, nil, "has not published side_effects"},
		"read-only before the fact": {nil, globalConfigNetworkFacts{}, nil, ""},
		"settable with the fact":    {[]string{"mdns_enabled_for"}, published, written, ""},
		"settable outside the fact": {[]string{"igmp_snooping_for"}, published, nil, "no side_effects for it on 10.6.109"},
		"fact on one release only": {
			[]string{"mdns_enabled_for"},
			globalConfigNetworkFacts{covered: map[string][]string{"10.6.109": {"mdns_enabled_for"}, "11.0.104": nil}, published: true},
			nil, "no side_effects for it on 11.0.104",
		},
		"settable beside the value's writer": {
			[]string{"mdns_enabled_for"}, reaching, written, "which unifi_network.multicast_dns writes",
		},
		"reaching a value nobody else writes": {[]string{"mdns_enabled_for"}, reaching, nil, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			findings := strings.Join(globalConfigNetworkWriterFindings(test.settable, test.facts, test.writers), "\n")
			if test.want == "" && findings != "" || test.want != "" && !strings.Contains(findings, test.want) {
				t.Errorf("findings = %q, want one containing %q", findings, test.want)
			}
		})
	}
}

// The lift is automatic, so reading the fact has to be shown both ways too.
func TestGlobalConfigNetworkSideEffectsDetection(t *testing.T) {
	release := func(version string, writes map[string]any) map[string]any {
		return map[string]any{"release": version, "behavior": map[string]any{"writes": writes}}
	}
	measured := map[string]any{"GlobalConfigNetwork": map[string]any{
		"side_effects": map[string]any{"mdns_enabled_for": "Network.mdns_enabled", "igmp_snooping_for": "none"},
	}}
	mirrorsOnly := map[string]any{"GlobalConfigNetwork": map[string]any{
		"mirrors": map[string]any{"mdns_enabled_for": "none"},
	}}
	notServed := map[string]any{"GlobalConfigNetwork": map[string]any{"not_served": "404"}}
	tests := map[string]struct {
		releases []any
		want     bool
	}{
		"published on every release": {[]any{release("a", measured), release("b", measured)}, true},
		"absent, as on today's SDK":  {[]any{release("a", map[string]any{}), release("b", map[string]any{})}, false},
		"on one release only":        {[]any{release("a", map[string]any{}), release("b", measured)}, false},
		"mirrors without side_effects": {
			[]any{release("a", mirrorsOnly), release("b", mirrorsOnly)}, false,
		},
		"a release that does not serve the type": {[]any{release("a", notServed), release("b", measured)}, true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			wrapper, err := json.Marshal(map[string]any{"releases": test.releases})
			if err != nil {
				t.Fatal(err)
			}
			facts, err := globalConfigNetworkSideEffects(wrapper)
			if err != nil {
				t.Fatal(err)
			}
			if facts.published != test.want {
				t.Errorf("published = %v, want %v (covered %v)", facts.published, test.want, facts.covered)
			}
		})
	}
}

// A mirror and a side effect both reach a value another resource may write,
// so the guard reads both; "none" reaches nothing.
func TestGlobalConfigNetworkFactsUnionMirrorsAndSideEffects(t *testing.T) {
	wrapper, err := json.Marshal(map[string]any{"releases": []any{
		map[string]any{"release": "a", "behavior": map[string]any{"writes": map[string]any{
			"GlobalConfigNetwork": map[string]any{
				"mirrors":      map[string]any{"default_security_posture": "SettingGlobalNetwork.default_security_posture"},
				"side_effects": map[string]any{"mdns_enabled_for": "SettingMdns.enabled_for,Network.mdns_enabled"},
			},
		}}},
		map[string]any{"release": "b", "behavior": map[string]any{"writes": map[string]any{
			"GlobalConfigNetwork": map[string]any{
				"mirrors":      map[string]any{"default_security_posture": "none"},
				"side_effects": map[string]any{"mdns_enabled_for": "none", "igmp_snooping_for": "none"},
			},
		}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := globalConfigNetworkSideEffects(wrapper)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"default_security_posture": {"SettingGlobalNetwork.default_security_posture"},
		"mdns_enabled_for":         {"SettingMdns.enabled_for", "Network.mdns_enabled"},
	}
	if !reflect.DeepEqual(facts.targets, want) {
		t.Errorf("targets = %v, want %v", facts.targets, want)
	}
}
