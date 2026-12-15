package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/sdkshape"
)

func TestDeriveKindCoversPointerScalars(t *testing.T) {
	tests := []struct {
		structural, terraform string
		pointer               bool
		want                  string
	}{
		{"string", "string", false, "StringField"},
		{"string", "string", true, "StringPtrField"},
		{"bool", "bool", true, "BoolPtrField"},
		{"int64", "int64", true, "Int64PtrField"},
		{"object", "single_nested", true, ""},
	}
	for _, test := range tests {
		f := mappingField{StructuralType: test.structural, TerraformType: test.terraform}
		if got := deriveKind(f, test.pointer); got != test.want {
			t.Errorf("deriveKind(%s/%s, pointer %v) = %q, want %q",
				test.structural, test.terraform, test.pointer, got, test.want)
		}
	}
}

func TestRenderBranchSetsEachWireFromThePolicy(t *testing.T) {
	members := map[string]sdkshape.Member{
		"purpose":  {GoName: "Purpose", String: true},
		"vpn_type": {GoName: "VPNType", Pointer: true, String: true},
		"enabled":  {GoName: "Enabled"},
	}
	doc := &mapping{Branch: map[string]string{"vpn_type": "wireguard-client", "purpose": "vpn-client"}}
	var b bytes.Buffer
	if err := renderBranch(&b, surface{name: "vpn_client"}, doc, members, "ui.Network"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`var vpnClientBranchWires = []string{"purpose", "vpn_type"}`,
		`s.Purpose = "vpn-client"`,
		`s.VPNType = new("wireguard-client")`,
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("rendered branch lacks %q:\n%s", want, b.String())
		}
	}

	doc.Branch = map[string]string{"enabled": "true"}
	if err := renderBranch(&b, surface{name: "vpn_client"}, doc, members, "ui.Network"); err == nil {
		t.Error("renderBranch() accepted a branch wire that is not a string field")
	}
	b.Reset()
	if err := renderBranch(&b, surface{name: "vpn_client"}, &mapping{}, members, "ui.Network"); err != nil || b.Len() != 0 {
		t.Errorf("renderBranch() with no branch wrote %q (err %v), want nothing", b.String(), err)
	}
}
