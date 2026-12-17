package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	floorArtifact  = `{"controller_version":"10.6.109","writes":{"Nat":{"required_on_create":["protocol"]}}}`
	newestArtifact = `{"controller_version":"11.0.104","writes":{"Nat":{"required_on_create":["protocol","name"]}}}`
)

var testReleases = []releaseArtifact{
	{Release: "10.6.109", Artifact: "schemas/behavior.floor.json"},
	{Release: "11.0.104", Artifact: "schemas/behavior.json"},
}

// behaviorModuleDir lays out a fake module root carrying the two artifacts
// testReleases names.
func behaviorModuleDir(t *testing.T, floor, newest string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"behavior.floor.json": floor, "behavior.json": newest} {
		if err := os.WriteFile(filepath.Join(dir, "schemas", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func Test_writeBehaviorArtifactWrapsEveryReleaseAndStampsItsSource(t *testing.T) {
	moduleDir := behaviorModuleDir(t, floorArtifact, newestArtifact)
	output := filepath.Join(t.TempDir(), "behavior.json")
	source := bootstrapSource{
		Repository: "github.com/jamesbraid/go-unifi",
		Version:    "v1.113.1",
		Commit:     "7d5c1431100adeadbeefdeadbeefdeadbeefdead",
	}

	if err := writeBehaviorArtifact(source, moduleDir, testReleases, nil, output); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		t.Error("the wrapper does not end with a newline")
	}
	var document behaviorDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("parse the wrapper: %v", err)
	}
	if document.FormatVersion != 2 {
		t.Errorf("format_version = %d, want 2", document.FormatVersion)
	}
	if document.Source.Repository != source.Repository ||
		document.Source.Version != source.Version ||
		document.Source.Commit != source.Commit {
		t.Errorf("source = %+v, want the resolved module's identity carried through", document.Source)
	}
	if len(document.Releases) != 2 {
		t.Fatalf("releases = %d, want 2", len(document.Releases))
	}
	digests := new(strings.Builder)
	for i, want := range []struct{ release, artifact, body string }{
		{"10.6.109", "schemas/behavior.floor.json", floorArtifact},
		{"11.0.104", "schemas/behavior.json", newestArtifact},
	} {
		got := document.Releases[i]
		if got.Release != want.release || got.Artifact != want.artifact {
			t.Errorf("releases[%d] = %s %s, want %s %s, oldest first", i, got.Release, got.Artifact, want.release, want.artifact)
		}
		sum := sha256.Sum256([]byte(want.body))
		digest := hex.EncodeToString(sum[:])
		if got.SHA256 != digest {
			t.Errorf("releases[%d].sha256 = %q, want the digest of the artifact bytes %q", i, got.SHA256, digest)
		}
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, got.Behavior); err != nil {
			t.Fatal(err)
		}
		if compacted.String() != want.body {
			t.Errorf("releases[%d].behavior = %s, want the artifact verbatim", i, compacted.String())
		}
		fmt.Fprintf(digests, "%s %s\n", want.release, digest)
	}
	sum := sha256.Sum256([]byte(digests.String()))
	if want := hex.EncodeToString(sum[:]); document.Source.SpecificationSHA256 != want {
		t.Errorf("specification_sha256 = %q, want the digest of the release digests %q",
			document.Source.SpecificationSHA256, want)
	}
}

func Test_writeBehaviorArtifactIsDeterministic(t *testing.T) {
	moduleDir := behaviorModuleDir(t, `{"writes":{}}`, `{"writes":{}}`)
	source := bootstrapSource{Repository: "r", Version: "v", Commit: "c"}
	outputs := make([][]byte, 2)
	for i := range outputs {
		output := filepath.Join(t.TempDir(), "behavior.json")
		if err := writeBehaviorArtifact(source, moduleDir, testReleases, nil, output); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		outputs[i] = raw
	}
	if !bytes.Equal(outputs[0], outputs[1]) {
		t.Error("two runs over the same module produced different wrapper bytes")
	}
}

func Test_writeBehaviorArtifactRefusesAModuleWithoutAnArtifact(t *testing.T) {
	err := writeBehaviorArtifact(bootstrapSource{}, t.TempDir(), testReleases, nil, filepath.Join(t.TempDir(), "behavior.json"))
	if err == nil || !strings.Contains(err.Error(), "10.6.109") {
		t.Fatalf("writeBehaviorArtifact() error = %v, want it to name the release whose artifact is missing", err)
	}
}

func Test_writeBehaviorArtifactRefusesAnEmptyReleaseTable(t *testing.T) {
	moduleDir := behaviorModuleDir(t, floorArtifact, newestArtifact)
	err := writeBehaviorArtifact(bootstrapSource{}, moduleDir, nil, nil, filepath.Join(t.TempDir(), "behavior.json"))
	if err == nil {
		t.Fatal("writeBehaviorArtifact() wrapped no releases without complaint")
	}
}

func Test_writeBehaviorArtifactRefusesAnInvalidArtifact(t *testing.T) {
	moduleDir := behaviorModuleDir(t, floorArtifact, `{"writes":`)
	err := writeBehaviorArtifact(bootstrapSource{}, moduleDir, testReleases, nil, filepath.Join(t.TempDir(), "behavior.json"))
	if err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("writeBehaviorArtifact() error = %v, want a refusal to wrap invalid JSON", err)
	}
}

// The two modes take disjoint flags; a directive mixing them is a typo, not
// a request this tool should guess its way through.
func Test_runRefusesBehaviorOutputAlongsideAStructBootstrap(t *testing.T) {
	var stderr bytes.Buffer
	exitCode := run([]string{
		"-package", "example.com/pkg",
		"-behavior-output", "behavior.json",
		"-struct", "Nat",
	}, &stderr)
	if exitCode != 2 || !strings.Contains(stderr.String(), "behavior-output stands alone") {
		t.Fatalf("run() = %d, stderr %q; want refusal naming the flag conflict", exitCode, stderr.String())
	}
}

// The UI and read-only facts live only in the SDK's Go table, so the wrapper carries them
// per release beside the artifact rather than inside it.
func Test_writeBehaviorArtifactCarriesTheGoTableFacts(t *testing.T) {
	moduleDir := behaviorModuleDir(t, floorArtifact, newestArtifact)
	output := filepath.Join(t.TempDir(), "behavior.json")
	sends := map[string]map[string][]map[string]string{
		"Network": {"wireguard_public_key": {{"vpn_type": "wireguard-client", "wireguard_client_mode": "manual"}}},
	}
	releases := []releaseArtifact{testReleases[0], testReleases[1]}
	releases[1].UISendsWhen = sends
	readOnly := map[string][]string{"BGPConfig": {"error", "last_error"}}
	releases[1].ReadOnly = readOnly

	sdkTypes := map[string][]string{
		"GlobalConfigNetwork": {"mdns_enabled_for"}, "Network": {"mdns_enabled"}, "SettingMdns": {"key", "mode"},
	}
	if err := writeBehaviorArtifact(bootstrapSource{}, moduleDir, releases, sdkTypes, output); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var document behaviorDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if document.Releases[0].UISendsWhen != nil {
		t.Errorf("releases[0].ui_sends_when = %v, want none: the floor published none", document.Releases[0].UISendsWhen)
	}
	if got := document.Releases[1].UISendsWhen; !reflect.DeepEqual(got, sends) {
		t.Errorf("releases[1].ui_sends_when = %v, want %v", got, sends)
	}
	if got := document.Releases[1].ReadOnly; !reflect.DeepEqual(got, readOnly) {
		t.Errorf("releases[1].read_only = %v, want %v", got, readOnly)
	}
	if want := []string{"GlobalConfigNetwork", "Network", "SettingMdns"}; !reflect.DeepEqual(document.SDKTypes, want) {
		t.Errorf("sdk_types = %v, want %v", document.SDKTypes, want)
	}
	if !reflect.DeepEqual(document.SDKTypeWires, sdkTypes) {
		t.Errorf("sdk_type_wires = %v, want %v", document.SDKTypeWires, sdkTypes)
	}
}

// A settings section's wires are its own and its embedded BaseSetting's.
// SettingMdns carries mode but not enabled_for: the controller's document
// has that field, go-unifi's definitions do not.
func Test_sdkTypeWiresIncludeEmbeddedWires(t *testing.T) {
	contract, err := loadSchemaResources()
	if err != nil {
		t.Fatal(err)
	}
	wires := contract.sdkTypeWires()
	mdns := wires["SettingMdns"]
	if !slices.IsSorted(mdns) {
		t.Errorf("SettingMdns wires are not sorted: %v", mdns)
	}
	for _, want := range []string{"mode", "key", "site_id"} {
		if !slices.Contains(mdns, want) {
			t.Errorf("SettingMdns wires %v lack %s", mdns, want)
		}
	}
	if slices.Contains(mdns, "enabled_for") {
		t.Errorf("SettingMdns wires %v carry enabled_for, which go-unifi does not model", mdns)
	}
	if !slices.Contains(wires["Network"], "mdns_enabled") {
		t.Errorf("Network wires lack mdns_enabled")
	}
	if _, ok := wires["Mdns"]; ok {
		t.Error("wires are keyed by the Go type name Mdns, not the SDK's own name")
	}
}

// A settings section's type is spelled by its schema resource (settings.Mdns
// is SettingMdns), and only the wire contract says so. A settings type the
// contract gives none is left out rather than guessed.
func Test_sdkTypeNamesSpellsTypesAsTheArtifactsDo(t *testing.T) {
	contract, err := loadSchemaResources()
	if err != nil {
		t.Fatal(err)
	}
	names := contract.sdkTypeNames()
	if !slices.IsSorted(names) {
		t.Errorf("schema resource names are not sorted: %v", names)
	}
	for _, want := range []string{"GlobalConfigNetwork", "Network", "SettingMdns", "SettingIgmpSnooping"} {
		if !slices.Contains(names, want) {
			t.Errorf("schema resource names lack %s", want)
		}
	}
	if slices.Contains(names, "Mdns") {
		t.Error("type names carry the Go type name Mdns, not the SDK's own name")
	}
}
