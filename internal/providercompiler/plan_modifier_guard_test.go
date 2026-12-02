package providercompiler

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// staleStateModifier copies a null state value into the plan. When the
// controller fills that attribute on write, the plan promised null and the
// apply fails as an inconsistent result: openvpn keys on unifi_vpn_server, then
// ipv6_setting_preference on unifi_wan. UseNonNullStateForUnknown keeps a
// non-null value the same way and leaves a null one unknown.
const staleStateModifier = "planmodifier.UseStateForUnknown()"

// TestNoSchemaPlansANullStateAsNull fails if the policy or the generated
// schemas carry UseStateForUnknown, so a newly generated attribute cannot
// bring the pattern back.
func TestNoSchemaPlansANullStateAsNull(t *testing.T) {
	scanned := 0
	for _, root := range []struct{ dir, ext string }{
		{"../../provider-codegen/policy", ".json"},
		{"../generated", ".go"},
	} {
		err := filepath.WalkDir(root.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != root.ext {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			for i, line := range strings.Split(string(raw), "\n") {
				if strings.Contains(line, staleStateModifier) {
					t.Errorf("%s:%d uses %s; use the UseNonNullStateForUnknown form so a "+
						"controller-filled value is accepted on write", path, i+1, staleStateModifier)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scan %s: %v", root.dir, err)
		}
	}
	// A wrong path would scan nothing and pass.
	if scanned < 50 {
		t.Fatalf("scanned only %d files; the policy or generated directory was not found", scanned)
	}
}
