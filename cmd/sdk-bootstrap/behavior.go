package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// behaviorDocument wraps the SDK's measured-behaviour artifacts, one per
// release the SDK serves, with the same source record every structural
// bootstrap carries, so the committed copy says which module the facts were
// measured against. SpecificationSHA256 digests the per-release digests in
// order -- the artifacts are their own specification.
type behaviorDocument struct {
	FormatVersion int               `json:"format_version"`
	Source        bootstrapSource   `json:"source"`
	Releases      []behaviorRelease `json:"releases"`
	// SDKTypes is every type name the SDK's wire contract ties to a struct,
	// spelled as the artifacts spell a type (see sdkTypeNames). A compile
	// refuses a fact naming any other type, since no surface could be
	// matched to it.
	SDKTypes []string `json:"sdk_types,omitempty"`
	// SDKTypeWires gives each of SDKTypes its top-level wires (see
	// sdkTypeWires), so a compile can tell a fact naming a field go-unifi
	// does not model.
	SDKTypeWires map[string][]string `json:"sdk_type_wires,omitempty"`
}

// behaviorRelease is one release's artifact, carried verbatim, with the
// facts the SDK publishes for that release only in its Go table.
type behaviorRelease struct {
	Release  string          `json:"release"`
	Artifact string          `json:"artifact"`
	SHA256   string          `json:"sha256"`
	Behavior json.RawMessage `json:"behavior"`
	// UISendsWhen is the release's unifi.ReleaseBehavior.UISendsWhen: read
	// from the controller's UI bundle, so the measured artifact never holds it.
	UISendsWhen map[string]map[string][]map[string]string `json:"ui_sends_when,omitempty"`
	// ReadOnly is the release's unifi.ReleaseBehavior.ReadOnly: the measured
	// read-only fields and those the controller's classes declare read-only.
	ReadOnly map[string][]string `json:"read_only,omitempty"`
}

// releaseArtifact names one release's artifact inside the SDK module, as the
// SDK's own BehaviorByRelease lists it, and carries that table's facts the
// artifact lacks.
type releaseArtifact struct {
	Release     string
	Artifact    string
	UISendsWhen map[string]map[string][]map[string]string
	ReadOnly    map[string][]string
}

// writeBehaviorArtifact copies every release's artifact out of the resolved
// module into one wrapper at output, oldest release first. The artifacts
// travel verbatim: this step stamps provenance, it never edits measured
// facts.
func writeBehaviorArtifact(source bootstrapSource, moduleDir string, releases []releaseArtifact, sdkTypes map[string][]string, output string) error {
	if moduleDir == "" {
		return fmt.Errorf("go list reported no directory for the SDK module")
	}
	if len(releases) == 0 {
		return fmt.Errorf("the SDK lists no release behaviour artifacts")
	}
	document := behaviorDocument{
		FormatVersion: 2, Source: source,
		SDKTypes: slices.Sorted(maps.Keys(sdkTypes)), SDKTypeWires: sdkTypes,
	}
	digests := new(strings.Builder)
	for _, release := range releases {
		path := filepath.Join(moduleDir, filepath.FromSlash(release.Artifact))
		raw, err := os.ReadFile(path) // #nosec G304 -- path comes from the SDK's own release table under the module go list resolved
		if err != nil {
			return fmt.Errorf("read the SDK's behaviour artifact for %s: %w", release.Release, err)
		}
		if !json.Valid(raw) {
			return fmt.Errorf("%s is not valid JSON", path)
		}
		sum := sha256.Sum256(raw)
		digest := hex.EncodeToString(sum[:])
		fmt.Fprintf(digests, "%s %s\n", release.Release, digest)
		document.Releases = append(document.Releases, behaviorRelease{
			Release:     release.Release,
			Artifact:    release.Artifact,
			SHA256:      digest,
			Behavior:    raw,
			UISendsWhen: release.UISendsWhen,
			ReadOnly:    release.ReadOnly,
		})
	}
	sum := sha256.Sum256([]byte(digests.String()))
	document.Source.SpecificationSHA256 = hex.EncodeToString(sum[:])
	encoded := new(strings.Builder)
	encoder := json.NewEncoder(encoded)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	if err := os.WriteFile(output, []byte(encoded.String()), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", output, err)
	}
	return nil
}
