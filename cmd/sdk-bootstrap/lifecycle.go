package main

import (
	"maps"
	"slices"
	"strings"

	unifi "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/go-unifi/wirecontract"
)

// sdkModulePath is the prefix wirecontract strips from a package path to key
// its types ("unifi.Network", "unifi/settings.Usg").
const sdkModulePath = "github.com/ubiquiti-community/go-unifi/"

// lifecycle mirrors unifi.Lifecycle in the bootstrap's own wire shape, copied
// verbatim: Since is the first release that has the field, Until the first
// that no longer does, and empty means the field reaches that end of the
// range the SDK serves.
type lifecycle struct {
	Since string `json:"since,omitempty"`
	Until string `json:"until,omitempty"`
}

// contractType is what the SDK's published wire contract says about one type.
type contractType struct {
	// SchemaResource is the SDK's own name for the type: the key
	// unifi.FieldLifecycle and the behaviour artifact use. It differs from
	// the Go type name for a settings section (settings.Usg is SettingUsg),
	// which is why it is read rather than assumed.
	SchemaResource string
	// Collection is the controller collection a generated resource type
	// belongs to, v1 or v2: the key unifi.SensitiveFieldsByCollection uses.
	Collection string
	// Envelope is the set of wires the contract marks as the document
	// envelope the controller adds to every stored object.
	Envelope map[string]bool
}

// schemaResources indexes the wire contract by package-qualified Go type.
type schemaResources map[string]contractType

func loadSchemaResources() (schemaResources, error) {
	contract, err := wirecontract.Load()
	if err != nil {
		return nil, err
	}
	types := make(schemaResources, len(contract.Types))
	for key, entry := range contract.Types {
		facts := contractType{SchemaResource: entry.SchemaResource, Collection: entry.Collection}
		for _, field := range entry.Fields {
			if field.Envelope {
				if facts.Envelope == nil {
					facts.Envelope = map[string]bool{}
				}
				facts.Envelope[field.Wire] = true
			}
		}
		types[key] = facts
	}
	return types, nil
}

// entry returns the contract's facts for goType in pkgPath, zero when the
// contract does not describe it.
func (s schemaResources) entry(pkgPath, goType string) contractType {
	return s[strings.TrimPrefix(pkgPath, sdkModulePath)+"."+goType]
}

// sdkTypeNames lists, sorted, the name each contract type goes by in the
// SDK's behaviour facts: its schema resource, or for a type of the top-level
// unifi package without one, its Go type name, which is then the name a
// bootstrap keys it by too. A settings type without a schema resource is
// left out: nothing published ties its Go name (Mdns) to the name the
// facts use for it.
func (s schemaResources) sdkTypeNames() []string {
	seen := map[string]bool{}
	for key, entry := range s {
		switch pkg, goType, _ := strings.Cut(key, "."); {
		case entry.SchemaResource != "":
			seen[entry.SchemaResource] = true
		case pkg == "unifi":
			seen[goType] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// lookup returns the schema resource for goType in pkgPath, or "" when the
// wire contract does not name one.
func (s schemaResources) lookup(pkgPath, goType string) string {
	return s.entry(pkgPath, goType).SchemaResource
}

// fieldLifecycles is unifi.FieldLifecycle's entry for one type, keyed by the
// dotted wire path the walk builds. Nil when the SDK records nothing for the
// type, which means every field exists on every release it serves.
type fieldLifecycles map[string]unifi.Lifecycle

func lifecyclesFor(schemaResource string) fieldLifecycles {
	if schemaResource == "" {
		return nil
	}
	return unifi.FieldLifecycle[schemaResource]
}

// at returns the lifecycle recorded for path, nil when there is none.
func (l fieldLifecycles) at(path string) *lifecycle {
	entry, ok := l[path]
	if !ok {
		return nil
	}
	return &lifecycle{Since: entry.Since, Until: entry.Until}
}

// structFacts resolves the per-struct facts a bootstrap records beside the
// field walk: the SDK's schema resource name and the type's own lifecycle.
// A hand-written SDK type the wire contract does not describe (PowerSupervisor,
// settings.Ipsec) has neither, and the bootstrap then records neither: the
// compiler falls back to the Go type name and finds no lifecycle, rather than
// this guessing a key.
func structFacts(names schemaResources, pkgPath, goType string) (string, fieldLifecycles, *lifecycle) {
	schemaResource := names.lookup(pkgPath, goType)
	lifecycles := lifecyclesFor(schemaResource)
	return schemaResource, lifecycles, lifecycles.at("")
}
