package main

import "testing"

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
