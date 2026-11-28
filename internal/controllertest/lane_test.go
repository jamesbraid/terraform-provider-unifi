package controllertest

import "testing"

func TestLaneFromEnv(t *testing.T) {
	for value, want := range map[string]string{
		"":           LaneStandalone,
		"standalone": LaneStandalone,
		"UOS":        LaneUOS,
	} {
		t.Setenv(envLane, value)
		got, err := LaneFromEnv()
		if err != nil || got != want {
			t.Errorf("%s=%q: LaneFromEnv() = %q, %v; want %q", envLane, value, got, err, want)
		}
	}
	t.Setenv(envLane, "11")
	if got, err := LaneFromEnv(); err == nil {
		t.Errorf("%s=11: LaneFromEnv() = %q, want an error naming the lanes", envLane, got)
	}
}

func TestUOSConsoleImageHonoursTheOverride(t *testing.T) {
	t.Setenv("UNIFI_TEST_UOS_IMAGE", "")
	if got := uosConsoleImage(); got != DefaultUOSConsoleImage {
		t.Errorf("uosConsoleImage() = %q, want the pinned %q", got, DefaultUOSConsoleImage)
	}
	t.Setenv("UNIFI_TEST_UOS_IMAGE", "example.invalid/uos:pinned")
	if got := uosConsoleImage(); got != "example.invalid/uos:pinned" {
		t.Errorf("uosConsoleImage() = %q, want the override", got)
	}
}
