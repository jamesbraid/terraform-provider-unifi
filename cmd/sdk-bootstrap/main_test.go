package main

import (
	"go/token"
	"go/types"
	"strings"
	"testing"
)

// tagged builds one struct field carrying a json tag.
func tagged(name string, kind types.BasicKind) *types.Var {
	return types.NewField(token.NoPos, nil, name, types.Typ[kind], false)
}

// embedded builds one anonymous struct field, which is how the SDK writes
// BaseSetting into every setting type.
func embedded(named *types.Named) *types.Var {
	return types.NewField(token.NoPos, nil, named.Obj().Name(), named, true)
}

// named wraps a struct so it can be embedded; an embedded field must have a
// named type.
func named(name string, underlying *types.Struct) *types.Named {
	return types.NewNamed(types.NewTypeName(token.NoPos, nil, name, nil), underlying, nil)
}

func fieldNames(fields []field) []string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, f.Name)
	}
	return out
}

// Test_walkPromotesEmbeddedStructFields pins the shape every go-unifi settings
// type has: an anonymous BaseSetting carrying the record ID, the site ID and `key`.
func Test_walkPromotesEmbeddedStructFields(t *testing.T) {
	base := types.NewStruct(
		[]*types.Var{
			tagged("ID", types.String),
			tagged("Key", types.String),
		},
		[]string{`json:"_id,omitempty"`, `json:"key"`},
	)
	outer := types.NewStruct(
		[]*types.Var{
			embedded(named("BaseSetting", base)),
			tagged("Code", types.Int64),
		},
		[]string{"", `json:"code,omitempty"`},
	)

	got := fieldNames(walker{}.walk(outer, "Outer", ""))

	want := []string{"_id", "code", "key"}
	if len(got) != len(want) {
		t.Fatalf("walk() returned %d fields %v, want %d %v -- an embedded field with no tag must be promoted, not skipped", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("walk()[%d] = %q, want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

// Test_walkKeepsATaggedEmbeddedFieldAsAMember guards the other half of the
// promotion rule: an embedded field WITH its own tag must stay a nested member.
func Test_walkKeepsATaggedEmbeddedFieldAsAMember(t *testing.T) {
	inner := types.NewStruct(
		[]*types.Var{tagged("Enabled", types.Bool)},
		[]string{`json:"enabled"`},
	)
	outer := types.NewStruct(
		[]*types.Var{
			types.NewField(token.NoPos, nil, "Inner", named("Inner", inner), true),
			tagged("Code", types.Int64),
		},
		[]string{`json:"inner"`, `json:"code,omitempty"`},
	)

	got := walker{}.walk(outer, "Outer", "")

	if names := fieldNames(got); len(names) != 2 || names[0] != "code" || names[1] != "inner" {
		t.Fatalf("walk() = %v, want [code inner]: a tagged embedded field is a member, not a promotion", names)
	}
	var innerField field
	for _, f := range got {
		if f.Name == "inner" {
			innerField = f
		}
	}
	if innerField.Type != "object" {
		t.Errorf("inner.Type = %q, want %q", innerField.Type, "object")
	}
	if names := fieldNames(innerField.Fields); len(names) != 1 || names[0] != "enabled" {
		t.Errorf("inner.Fields = %v, want [enabled]", names)
	}
}

// Test_walkRecordsLifecycleAndEnvelope pins the two per-field facts the
// compiler gives omitted fields their reasons from: FieldLifecycle keyed by
// the dotted path from the walked type's root, and the embedded struct a
// field is promoted from.
func Test_walkRecordsLifecycleAndEnvelope(t *testing.T) {
	base := types.NewStruct([]*types.Var{tagged("ID", types.String)}, []string{`json:"_id,omitempty"`})
	inner := types.NewStruct([]*types.Var{tagged("Voltage", types.Int64)}, []string{`json:"rated_voltage"`})
	outer := types.NewStruct(
		[]*types.Var{
			embedded(named("BaseSetting", base)),
			types.NewField(token.NoPos, nil, "Override", named("Override", inner), false),
			tagged("Relay", types.String),
		},
		[]string{"", `json:"vbms_override"`, `json:"alarm_relay_config"`},
	)
	w := walker{lifecycles: fieldLifecycles{
		"alarm_relay_config":          {Since: "11.0.104"},
		"vbms_override.rated_voltage": {Since: "11.0.104"},
		// Keyed by the nested field's own name, not its path: must not match.
		"rated_voltage": {Until: "1.0.0"},
	}}

	got := map[string]field{}
	for _, f := range w.walk(outer, "Outer", "") {
		got[f.Name] = f
	}

	if got["_id"].EmbeddedFrom != "BaseSetting" {
		t.Errorf("_id.EmbeddedFrom = %q, want BaseSetting", got["_id"].EmbeddedFrom)
	}
	if got["alarm_relay_config"].EmbeddedFrom != "" {
		t.Errorf("alarm_relay_config.EmbeddedFrom = %q, want empty: it is the type's own field", got["alarm_relay_config"].EmbeddedFrom)
	}
	if lc := got["alarm_relay_config"].Lifecycle; lc == nil || lc.Since != "11.0.104" {
		t.Errorf("alarm_relay_config.Lifecycle = %+v, want since 11.0.104", lc)
	}
	if got["vbms_override"].Lifecycle != nil {
		t.Errorf("vbms_override.Lifecycle = %+v, want none", got["vbms_override"].Lifecycle)
	}
	nested := got["vbms_override"].Fields
	if len(nested) != 1 || nested[0].Lifecycle == nil || nested[0].Lifecycle.Since != "11.0.104" {
		t.Errorf("vbms_override.rated_voltage = %+v, want since 11.0.104 from its dotted path", nested)
	}
}

// The wire contract's envelope marks only the walked type's own top level:
// a nested member that happens to share an envelope wire name is content.
func Test_walkMarksTheContractEnvelopeAtTheTopOnly(t *testing.T) {
	inner := types.NewStruct([]*types.Var{tagged("SiteID", types.String)}, []string{`json:"site_id"`})
	outer := types.NewStruct(
		[]*types.Var{
			tagged("SiteID", types.String),
			types.NewField(token.NoPos, nil, "Nested", named("Nested", inner), false),
			tagged("Name", types.String),
		},
		[]string{`json:"site_id"`, `json:"nested"`, `json:"name"`},
	)
	w := walker{envelope: map[string]bool{"site_id": true}}
	got := map[string]field{}
	for _, f := range w.walk(outer, "Outer", "") {
		got[f.Name] = f
	}
	if !got["site_id"].Envelope || got["name"].Envelope {
		t.Errorf("site_id.Envelope = %v, name.Envelope = %v; want only site_id marked", got["site_id"].Envelope, got["name"].Envelope)
	}
	if nested := got["nested"].Fields; len(nested) != 1 || nested[0].Envelope {
		t.Errorf("nested.site_id = %+v, want it unmarked", nested)
	}
}

// The real contract names a v2 type's collection, which its client file
// cannot, and marks the envelope a rest type carries.
func TestContractNamesCollectionsAndEnvelopes(t *testing.T) {
	contract, err := loadSchemaResources()
	if err != nil {
		t.Fatal(err)
	}
	unifiPackage := sdkModulePath + "unifi"
	if got := contract.entry(unifiPackage, "WireGuardPeer").Collection; got != "wireguardpeer" {
		t.Errorf("WireGuardPeer collection = %q, want wireguardpeer", got)
	}
	network := contract.entry(unifiPackage, "Network")
	if network.Collection != "networkconf" || !network.Envelope["site_id"] || network.Envelope["name"] {
		t.Errorf("Network = %+v, want collection networkconf with site_id, not name, in its envelope", network)
	}
}

func Test_resolveCollection(t *testing.T) {
	tests := []struct{ contract, rest, want string }{
		{"wireguardpeer", "", "wireguardpeer"},
		{"networkconf", "networkconf", "networkconf"},
		{"", "setting", "setting"},
		{"", "", ""},
	}
	for _, test := range tests {
		if got, err := resolveCollection("T", test.contract, test.rest); err != nil || got != test.want {
			t.Errorf("resolveCollection(%q, %q) = %q, %v; want %q", test.contract, test.rest, got, err, test.want)
		}
	}
	if _, err := resolveCollection("T", "user", "account"); err == nil || !strings.Contains(err.Error(), `"user"`) {
		t.Errorf("resolveCollection() with disagreeing sources error = %v, want a refusal naming both", err)
	}
}
