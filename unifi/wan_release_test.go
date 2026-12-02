package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// These tests drive unifi_wan through the provider's protocol server rather
// than calling the resource's methods: private state only exists as the bytes
// the framework hands core and gets back, and the claims under test -- Create
// records the flag, Read and Update carry it, Delete obeys it -- are claims
// about those bytes.

const (
	seededWANID  = "aaaaaaaaaaaaaaaaaaaaaaaa"
	createdWANID = "bbbbbbbbbbbbbbbbbbbbbbbb"
)

// wanController is a networkconf collection that refuses a second WAN in a
// group the way the controller does, so the provider's adopt path runs.
type wanController struct {
	networks map[string]map[string]any
	deleted  []string
	// fillOnUpdate are fields the controller writes into a network on every
	// PUT, as Network 11 fills ipv6_setting_preference.
	fillOnUpdate map[string]any
}

func newWANController() *wanController {
	return &wanController{networks: map[string]map[string]any{
		seededWANID: {
			"_id": seededWANID, "name": "Internet 1", "purpose": "wan",
			"wan_networkgroup": "WAN", "wan_type": "dhcp", "enabled": true,
		},
	}}
}

func (c *wanController) serve(t *testing.T) string {
	t.Helper()
	reply := func(w http.ResponseWriter, status int, rc, msg string, data []any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"meta": map[string]any{"rc": rc, "msg": msg},
			"data": data,
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.6.101"}}`))
			return
		}
		_, id, hasID := strings.Cut(req.URL.Path, "/rest/networkconf/")
		var body map[string]any
		if raw, _ := io.ReadAll(req.Body); len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("the provider sent a body that is not an object: %v", err)
			}
		}
		switch {
		case req.Method == http.MethodGet && !hasID:
			all := make([]any, 0, len(c.networks))
			for _, n := range c.networks {
				all = append(all, n)
			}
			reply(w, http.StatusOK, "ok", "", all)
		case req.Method == http.MethodGet:
			n, ok := c.networks[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			reply(w, http.StatusOK, "ok", "", []any{n})
		case req.Method == http.MethodPost:
			for _, n := range c.networks {
				if n["purpose"] == "wan" && n["wan_networkgroup"] == body["wan_networkgroup"] {
					reply(w, http.StatusBadRequest, "error",
						"api.err.WanConfigurationForNetworkGroupAlreadyExists", []any{})
					return
				}
			}
			body["_id"] = createdWANID
			c.networks[createdWANID] = body
			reply(w, http.StatusOK, "ok", "", []any{body})
		case req.Method == http.MethodPut:
			n, ok := c.networks[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			for k, v := range body {
				n[k] = v
			}
			for k, v := range c.fillOnUpdate {
				n[k] = v
			}
			reply(w, http.StatusOK, "ok", "", []any{n})
		case req.Method == http.MethodDelete:
			c.deleted = append(c.deleted, id)
			delete(c.networks, id)
			reply(w, http.StatusOK, "ok", "", []any{})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// wanProtocol is a configured provider server plus the unifi_wan schema type
// every request is encoded against.
type wanProtocol struct {
	server tfprotov6.ProviderServer
	typ    tftypes.Object
}

func newWANProtocol(t *testing.T, controllerURL string) *wanProtocol {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	providerType, ok := schemas.Provider.ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the provider schema is not an object")
	}
	config := protoObject(t, providerType, map[string]tftypes.Value{
		"api_url": tftypes.NewValue(tftypes.String, controllerURL),
		"api_key": tftypes.NewValue(tftypes.String, "test-key"),
	})
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: config})
	if err != nil {
		t.Fatalf("ConfigureProvider: %v", err)
	}
	requireNoProtoErrors(t, "ConfigureProvider", configured.Diagnostics)
	typ, ok := schemas.ResourceSchemas["unifi_wan"].ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the unifi_wan schema is not an object")
	}
	return &wanProtocol{server: server, typ: typ}
}

// protoObject builds a value of typ with every attribute null except those set.
func protoObject(t *testing.T, typ tftypes.Object, set map[string]tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	values := make(map[string]tftypes.Value, len(typ.AttributeTypes))
	for name, attrType := range typ.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	for name, value := range set {
		if _, ok := typ.AttributeTypes[name]; !ok {
			t.Fatalf("the schema has no attribute %q", name)
		}
		values[name] = value
	}
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, values))
	if err != nil {
		t.Fatalf("encode the object: %v", err)
	}
	return &dv
}

func requireNoProtoErrors(t *testing.T, call string, diags []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s: %s", call, d.Summary, d.Detail)
		}
	}
}

func (p *wanProtocol) config(t *testing.T, name, group string) *tfprotov6.DynamicValue {
	t.Helper()
	set := map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, name),
		"type": tftypes.NewValue(tftypes.String, "dhcp"),
	}
	if group != "" {
		set["networkgroup"] = tftypes.NewValue(tftypes.String, group)
	}
	return protoObject(t, p.typ, set)
}

func (p *wanProtocol) null(t *testing.T) *tfprotov6.DynamicValue {
	t.Helper()
	dv, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, nil))
	if err != nil {
		t.Fatalf("encode null state: %v", err)
	}
	return &dv
}

// wanStored is what core holds for the resource between calls.
type wanStored struct {
	state    *tfprotov6.DynamicValue
	identity *tfprotov6.ResourceIdentityData
	private  []byte
}

// apply plans config against prior and applies the plan, as core does for a
// create (prior.state nil) or an update.
func (p *wanProtocol) apply(t *testing.T, prior wanStored, config *tfprotov6.DynamicValue) wanStored {
	t.Helper()
	ctx := context.Background()
	priorState := prior.state
	if priorState == nil {
		priorState = p.null(t)
	}
	plan, err := p.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "unifi_wan",
		PriorState:       priorState,
		ProposedNewState: config,
		Config:           config,
		PriorPrivate:     prior.private,
		PriorIdentity:    prior.identity,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", plan.Diagnostics)
	applied, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:        "unifi_wan",
		PriorState:      priorState,
		PlannedState:    plan.PlannedState,
		Config:          config,
		PlannedPrivate:  plan.PlannedPrivate,
		PlannedIdentity: plan.PlannedIdentity,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "ApplyResourceChange", applied.Diagnostics)
	return wanStored{state: applied.NewState, identity: applied.NewIdentity, private: applied.Private}
}

func (p *wanProtocol) read(t *testing.T, stored wanStored) wanStored {
	t.Helper()
	resp, err := p.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:        "unifi_wan",
		CurrentState:    stored.state,
		CurrentIdentity: stored.identity,
		Private:         stored.private,
	})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	requireNoProtoErrors(t, "ReadResource", resp.Diagnostics)
	return wanStored{state: resp.NewState, identity: resp.NewIdentity, private: resp.Private}
}

// destroy applies a destroy plan and returns its warnings.
func (p *wanProtocol) destroy(t *testing.T, stored wanStored) []*tfprotov6.Diagnostic {
	t.Helper()
	resp, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:        "unifi_wan",
		PriorState:      stored.state,
		PlannedState:    p.null(t),
		Config:          p.null(t),
		PlannedPrivate:  stored.private,
		PlannedIdentity: stored.identity,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange (destroy): %v", err)
	}
	requireNoProtoErrors(t, "ApplyResourceChange (destroy)", resp.Diagnostics)
	var warnings []*tfprotov6.Diagnostic
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning {
			warnings = append(warnings, d)
		}
	}
	return warnings
}

// adoptedFlag decodes the flag from the private-state bytes core stores. The
// framework writes them as a JSON object whose values are base64 of each
// key's own JSON value.
func adoptedFlag(t *testing.T, private []byte) (value string, present bool) {
	t.Helper()
	if len(private) == 0 {
		return "", false
	}
	var keys map[string][]byte
	if err := json.Unmarshal(private, &keys); err != nil {
		t.Fatalf("private state %q does not decode: %v", private, err)
	}
	raw, ok := keys[wanAdoptedKey]
	return string(raw), ok
}

func requireAdoptedFlag(t *testing.T, step string, private []byte, want string) {
	t.Helper()
	got, present := adoptedFlag(t, private)
	if !present {
		t.Fatalf("after %s the private state %q carries no %q key", step, private, wanAdoptedKey)
	}
	if got != want {
		t.Fatalf("after %s %q = %s, want %s", step, wanAdoptedKey, got, want)
	}
}

func requireReleased(t *testing.T, controller *wanController, warnings []*tfprotov6.Diagnostic, id string) {
	t.Helper()
	if len(controller.deleted) != 0 {
		t.Errorf("destroy deleted %v from the controller; an adopted WAN must be left alone",
			controller.deleted)
	}
	if _, ok := controller.networks[id]; !ok {
		t.Errorf("WAN %s is gone from the controller after destroy", id)
	}
	if len(warnings) != 1 || warnings[0].Summary != "WAN Released, Not Deleted" {
		t.Fatalf("destroy warnings = %v, want one \"WAN Released, Not Deleted\"", warnings)
	}
	if !strings.Contains(warnings[0].Detail, id) {
		t.Errorf("the warning does not name the WAN's id %s: %s", id, warnings[0].Detail)
	}
}

func TestWANCreateThatAdoptsReleasesOnDestroy(t *testing.T) {
	controller := newWANController()
	p := newWANProtocol(t, controller.serve(t))

	stored := p.apply(t, wanStored{}, p.config(t, "uplink", ""))
	requireAdoptedFlag(t, "create", stored.private, "true")
	if _, ok := controller.networks[createdWANID]; ok {
		t.Fatal("the fake stored a second WAN in group WAN; the adopt path never ran")
	}

	stored = p.read(t, stored)
	requireAdoptedFlag(t, "read", stored.private, "true")
	stored = p.apply(t, stored, p.config(t, "uplink-renamed", ""))
	requireAdoptedFlag(t, "update", stored.private, "true")
	if got := controller.networks[seededWANID]["name"]; got != "uplink-renamed" {
		t.Fatalf("the update did not reach the adopted WAN: name = %v", got)
	}

	warnings := p.destroy(t, stored)
	requireReleased(t, controller, warnings, seededWANID)
	if !strings.Contains(warnings[0].Detail, "uplink-renamed") {
		t.Errorf("the warning does not name the WAN: %s", warnings[0].Detail)
	}
}

func TestWANCreateInAFreeGroupDeletesOnDestroy(t *testing.T) {
	controller := newWANController()
	p := newWANProtocol(t, controller.serve(t))

	stored := p.apply(t, wanStored{}, p.config(t, "backup", "WAN2"))
	requireAdoptedFlag(t, "create", stored.private, "false")
	if _, ok := controller.networks[createdWANID]; !ok {
		t.Fatal("the create stored no new WAN")
	}

	stored = p.read(t, stored)
	requireAdoptedFlag(t, "read", stored.private, "false")
	stored = p.apply(t, stored, p.config(t, "backup-renamed", "WAN2"))
	requireAdoptedFlag(t, "update", stored.private, "false")

	if warnings := p.destroy(t, stored); len(warnings) != 0 {
		t.Errorf("destroy of a created WAN warned: %v", warnings)
	}
	if len(controller.deleted) != 1 || controller.deleted[0] != createdWANID {
		t.Errorf("destroy deleted %v, want exactly the created WAN %s", controller.deleted, createdWANID)
	}
	if _, ok := controller.networks[seededWANID]; !ok {
		t.Error("destroying the WAN2 resource removed the primary WAN")
	}
}

func TestWANImportReleasesOnDestroy(t *testing.T) {
	controller := newWANController()
	p := newWANProtocol(t, controller.serve(t))

	imported, err := p.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: "unifi_wan",
		ID:       seededWANID,
	})
	if err != nil {
		t.Fatalf("ImportResourceState: %v", err)
	}
	requireNoProtoErrors(t, "ImportResourceState", imported.Diagnostics)
	if len(imported.ImportedResources) != 1 {
		t.Fatalf("imported %d resources, want 1", len(imported.ImportedResources))
	}
	resource := imported.ImportedResources[0]
	requireAdoptedFlag(t, "import", resource.Private, "true")

	stored := p.read(t, wanStored{state: resource.State, identity: resource.Identity, private: resource.Private})
	requireAdoptedFlag(t, "the post-import read", stored.private, "true")

	requireReleased(t, controller, p.destroy(t, stored), seededWANID)
}

// State written before the flag existed has no private state at all. The WAN
// here really was created by the provider, which is the point: without the
// flag nothing can prove it, so destroy must release it anyway.
func TestWANStateWithoutTheFlagReleasesOnDestroy(t *testing.T) {
	controller := newWANController()
	p := newWANProtocol(t, controller.serve(t))

	stored := p.apply(t, wanStored{}, p.config(t, "backup", "WAN2"))
	stored.private = nil

	stored = p.read(t, stored)
	if value, present := adoptedFlag(t, stored.private); present {
		t.Fatalf("read invented %q = %s for state that never had it", wanAdoptedKey, value)
	}
	requireReleased(t, controller, p.destroy(t, stored), createdWANID)
}

func TestWANWasAdopted(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  []byte
		want bool
	}{
		{"no key", nil, true},
		{"adopted", []byte("true"), true},
		{"created", []byte("false"), false},
		{"not a bool", []byte(`"created"`), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, diags := wanWasAdopted(context.Background(), fakeWANPrivate{wanAdoptedKey: tc.raw})
			if diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}
			if got != tc.want {
				t.Errorf("wanWasAdopted = %v, want %v", got, tc.want)
			}
		})
	}
}

// fakeWANPrivate stands in for the framework's private-state handle, whose
// type is internal to the framework. A nil value reads as an absent key.
type fakeWANPrivate map[string][]byte

func (f fakeWANPrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return f[key], nil
}

func (f fakeWANPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	f[key] = value
	return nil
}
