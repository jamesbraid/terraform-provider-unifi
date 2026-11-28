package controllertest

import (
	"os"
	"strings"
	"testing"

	"github.com/ubiquiti-community/go-unifi/unifi"
)

// The README states the controller versions in prose, which no generator can
// write; this keeps the sentences from lying after a bump.
func TestREADMEStatesTheLockedControllerVersion(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"serves UniFi Network " + unifi.FloorVersion + " through " + unifi.UnifiVersion + ".",
		"Acceptance tests run against UniFi Network " + unifi.FloorVersion + " as a standalone controller,",
		"With `UNIFI_TEST_LANE=uos` they run against UniFi Network " + unifi.UnifiVersion + " on a UniFi OS console",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("README.md does not contain %q; update the sentence to the versions the SDK is locked to", want)
		}
	}
}
