package unifi

import (
	"context"
	"maps"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// These tests hand PlanResourceChange the proposal Terraform core makes for
// an unset Optional+Computed nested attribute whose prior value holds a
// non-Computed child: null for the whole attribute, because core concludes
// configuration must once have set it. Nothing changed, so the plan must be
// the prior state, with no attribute turned "(known after apply)".

func unconfiguredSchemas(t *testing.T) (tfprotov6.ProviderServer, map[string]*tfprotov6.Schema) {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}
	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	return server, schemas.ResourceSchemas
}

// objectValue builds a value of typ with every attribute null except those set.
func objectValue(t *testing.T, typ tftypes.Object, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	values := make(map[string]tftypes.Value, len(typ.AttributeTypes))
	for name, attrType := range typ.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	for name, v := range set {
		if _, ok := typ.AttributeTypes[name]; !ok {
			t.Fatalf("the schema has no attribute %q", name)
		}
		values[name] = v
	}
	return tftypes.NewValue(typ, values)
}

func attrType(t *testing.T, typ tftypes.Object, name string) tftypes.Object {
	t.Helper()
	obj, ok := typ.AttributeTypes[name].(tftypes.Object)
	if !ok {
		t.Fatalf("attribute %q is not an object", name)
	}
	return obj
}

func dynamicValue(t *testing.T, typ tftypes.Type, v tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	dv, err := tfprotov6.NewDynamicValue(typ, v)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return &dv
}

// planUnchanged plans prior against config with proposed as core's
// proposal and fails unless the plan is exactly prior.
func planUnchanged(t *testing.T, server tfprotov6.ProviderServer, typeName string,
	typ tftypes.Object, prior, config, proposed tftypes.Value,
) {
	t.Helper()
	resp, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       dynamicValue(t, typ, prior),
		ProposedNewState: dynamicValue(t, typ, proposed),
		Config:           dynamicValue(t, typ, config),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
	planned, err := resp.PlannedState.Unmarshal(typ)
	if err != nil {
		t.Fatalf("decode the plan: %v", err)
	}
	if planned.Equal(prior) {
		return
	}
	diffs, _ := prior.Diff(planned)
	for _, d := range diffs {
		t.Errorf("%s: unchanged resource plans %s as %v, prior %v", typeName, d.Path, d.Value2, d.Value1)
	}
}

// TestNetworkUnchangedWithControllerFilledDHCPv6PlansNoChange is the real
// site's default network on Network 11.0.104: configuration sets no
// dhcp_v6_server, the controller filled its lease, and dhcp_server.boot,
// ipv6_ra_valid_lifetime and ipv6_static_subnet are null in state. Every
// network shaped like this planned an update with those attributes unknown.
func TestNetworkUnchangedWithControllerFilledDHCPv6PlansNoChange(t *testing.T) {
	server, schemas := unconfiguredSchemas(t)
	typ, ok := schemas["unifi_network"].ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the unifi_network schema is not an object")
	}
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	boolean := func(b bool) tftypes.Value { return tftypes.NewValue(tftypes.Bool, b) }
	dhcpType := attrType(t, typ, "dhcp_server")
	dhcp := objectValue(t, dhcpType, map[string]tftypes.Value{
		"enabled":   boolean(true),
		"leasetime": str("24h0m0s"),
		"start":     str("192.168.1.100"),
		"stop":      str("192.168.1.150"),
		"boot":      objectValue(t, attrType(t, dhcpType, "boot"), map[string]tftypes.Value{"enabled": boolean(false)}),
	})
	configured := map[string]tftypes.Value{
		"name":                       str("Default"),
		"site":                       str("default"),
		"subnet":                     str("192.168.1.1/24"),
		"domain_name":                str("mgmt"),
		"setting_preference":         str("manual"),
		"ipv6_ra":                    boolean(true),
		"ipv6_ra_preferred_lifetime": str("4h0m0s"),
		"dhcp_server":                dhcp,
	}
	config := objectValue(t, typ, configured)

	stored := map[string]tftypes.Value{
		"id":      str("42ba08da-7597-40b2-8cb1-9be87f3a2910"),
		"purpose": str("corporate"),
		"dhcp_v6_server": objectValue(t, attrType(t, typ, "dhcp_v6_server"), map[string]tftypes.Value{
			"dns_auto": boolean(true),
			"enabled":  boolean(false),
			"lease":    tftypes.NewValue(tftypes.Number, 86400),
			"start":    str("::2"),
			"stop":     str("::7d1"),
		}),
	}
	for k, v := range configured {
		stored[k] = v
	}
	prior := objectValue(t, typ, stored)

	// lease is not Computed, so core proposes null for the whole block.
	stored = maps.Clone(stored)
	stored["dhcp_v6_server"] = tftypes.NewValue(typ.AttributeTypes["dhcp_v6_server"], nil)
	proposed := objectValue(t, typ, stored)

	planUnchanged(t, server, "unifi_network", typ, prior, config, proposed)
}

// createdState is what a create of config plans, with each value left to
// the controller null: a prior state carrying the schema's defaults.
func createdState(t *testing.T, server tfprotov6.ProviderServer, typeName string,
	typ tftypes.Object, config tftypes.Value,
) map[string]tftypes.Value {
	t.Helper()
	resp, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       dynamicValue(t, typ, tftypes.NewValue(typ, nil)),
		ProposedNewState: dynamicValue(t, typ, config),
		Config:           dynamicValue(t, typ, config),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
	planned, err := resp.PlannedState.Unmarshal(typ)
	if err != nil {
		t.Fatalf("decode the create plan: %v", err)
	}
	known, err := tftypes.Transform(planned, func(_ *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if !v.IsKnown() {
			return tftypes.NewValue(v.Type(), nil), nil
		}
		return v, nil
	})
	if err != nil {
		t.Fatalf("null the unknowns: %v", err)
	}
	var attrs map[string]tftypes.Value
	if err := known.As(&attrs); err != nil {
		t.Fatalf("the create plan is not an object: %v", err)
	}
	return attrs
}

// TestUnchangedResourcesPlanNoChange gives every resource with an
// Optional+Computed nested attribute the same proposal: the attribute null,
// its prior value present, nothing else configured or changed.
func TestUnchangedResourcesPlanNoChange(t *testing.T) {
	server, schemas := unconfiguredSchemas(t)
	names := make([]string, 0, len(schemas))
	for name := range schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	exercised := map[string]bool{}
	for _, name := range names {
		typ, ok := schemas[name].ValueType().(tftypes.Object)
		if !ok {
			continue
		}
		for _, a := range schemas[name].Block.Attributes {
			if a.NestedType == nil || !a.Optional || !a.Computed {
				continue
			}
			var present tftypes.Value
			switch at := typ.AttributeTypes[a.Name].(type) {
			case tftypes.Object:
				present = objectValue(t, at, nil)
			case tftypes.List:
				present = tftypes.NewValue(at, []tftypes.Value{})
			case tftypes.Set:
				present = tftypes.NewValue(at, []tftypes.Value{})
			case tftypes.Map:
				present = tftypes.NewValue(at, map[string]tftypes.Value{})
			default:
				t.Fatalf("%s.%s: unexpected nested type %T", name, a.Name, at)
			}
			t.Run(name+"."+a.Name, func(t *testing.T) {
				config := objectValue(t, typ, nil)
				stored := createdState(t, server, name, typ, config)
				if _, ok := typ.AttributeTypes["id"]; ok {
					stored["id"] = tftypes.NewValue(tftypes.String, "prior-id")
				}
				proposed := maps.Clone(stored)
				stored[a.Name] = present
				proposed[a.Name] = tftypes.NewValue(typ.AttributeTypes[a.Name], nil)
				planUnchanged(t, server, name, typ, tftypes.NewValue(typ, stored), config,
					tftypes.NewValue(typ, proposed))
			})
			exercised[name] = true
		}
	}
	for _, want := range []string{"unifi_network", "unifi_wan", "unifi_setting", "unifi_wlan"} {
		if !exercised[want] {
			t.Errorf("%s has no Optional+Computed nested attribute; the schema walk is broken", want)
		}
	}
}
