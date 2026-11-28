package unifi

import (
	"os"
	"testing"

	ui "github.com/ubiquiti-community/go-unifi/unifi"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/controllertest"
)

// skipUnlessServed skips an acceptance test whose SDK type the running
// controller's release no longer serves. The version is the one the harness
// verified and exported, and the SDK's measurement decides, so the skip
// follows whichever lane is running.
func skipUnlessServed(t *testing.T, sdkType string) {
	t.Helper()
	// A name the SDK does not list would never skip, which reads the same as
	// a served type. Refuse it, including once the SDK serves the type again
	// and the call has become dead weight.
	if _, ok := ui.NotServed[sdkType]; !ok {
		t.Fatalf("skipUnlessServed(%q): ui.NotServed does not list that type", sdkType)
	}
	if os.Getenv("TF_ACC") == "" {
		return // resource.Test skips on its own
	}
	version := os.Getenv(controllertest.ControllerVersionEnv)
	if version == "" {
		t.Fatalf("%s is unset: the acceptance harness did not export the controller's version",
			controllertest.ControllerVersionEnv)
	}
	if observed, gone := ui.BehaviorFor(version).NotServed[sdkType]; gone {
		t.Skipf("UniFi Network %s does not serve %s (%s)", version, sdkType, observed)
	}
}

func TestSkipUnlessServedFollowsTheExportedRelease(t *testing.T) {
	t.Setenv("TF_ACC", "1")
	for _, testCase := range []struct {
		version  string
		wantSkip bool
	}{
		{ui.FloorVersion, false},
		{ui.UnifiVersion, true},
	} {
		t.Setenv(controllertest.ControllerVersionEnv, testCase.version)
		var inner *testing.T
		t.Run(testCase.version, func(t *testing.T) {
			inner = t
			skipUnlessServed(t, "FirewallRule")
		})
		if inner.Skipped() != testCase.wantSkip {
			t.Errorf("%s: skipped = %v, want %v", testCase.version, inner.Skipped(), testCase.wantSkip)
		}
	}
}
