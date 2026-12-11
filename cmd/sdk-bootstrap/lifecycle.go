package main

import (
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

// schemaResources is the SDK's own name for each type, from the wire
// contract it publishes: the key unifi.FieldLifecycle and the behaviour
// artifact use. It differs from the Go type name for a settings section
// (settings.Usg is SettingUsg), which is why it is read rather than assumed.
type schemaResources map[string]string

func loadSchemaResources() (schemaResources, error) {
	contract, err := wirecontract.Load()
	if err != nil {
		return nil, err
	}
	names := make(schemaResources, len(contract.Types))
	for key, entry := range contract.Types {
		if entry.SchemaResource != "" {
			names[key] = entry.SchemaResource
		}
	}
	return names, nil
}

// lookup returns the schema resource for goType in pkgPath, or "" when the
// wire contract does not name one.
func (s schemaResources) lookup(pkgPath, goType string) string {
	return s[strings.TrimPrefix(pkgPath, sdkModulePath)+"."+goType]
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
