package controllertest

import (
	"slices"
	"testing"
	"time"

	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
)

// The label as the published 6.0.21-rc images carry it.
const publishedRuntimeLabel = `{"schema":1,"cap_drop":["ALL"],"cap_add":["SYS_ADMIN","SETPCAP"],` +
	`"security_opt":["apparmor=unconfined"],"cgroupns":"host",` +
	`"volumes":{"/sys/fs/cgroup":{"bind":"/sys/fs/cgroup","mode":"rw"}},` +
	`"tmpfs":{"/run":"exec","/var/opt/unifi/tmp":"size=64m"},` +
	`"data_volume":"/unifi","stop_signal":"SIGRTMIN+3"}`

func TestUOSRuntimeLabelBecomesTheHostConfig(t *testing.T) {
	runtime, err := parseUOSRuntime(publishedRuntimeLabel)
	if err != nil {
		t.Fatal(err)
	}
	var hc container.HostConfig
	runtime.apply(&hc)
	if !slices.Equal(hc.CapDrop, []string{"ALL"}) || !slices.Contains(hc.CapAdd, "SETPCAP") {
		t.Errorf("caps: drop %v add %v", hc.CapDrop, hc.CapAdd)
	}
	if !slices.Contains(hc.SecurityOpt, "apparmor=unconfined") || hc.CgroupnsMode != "host" {
		t.Errorf("security %v, cgroupns %q", hc.SecurityOpt, hc.CgroupnsMode)
	}
	if !slices.Contains(hc.Binds, "/sys/fs/cgroup:/sys/fs/cgroup:rw") {
		t.Errorf("binds %v", hc.Binds)
	}
	if hc.Tmpfs["/var/opt/unifi/tmp"] != "size=64m" || hc.Tmpfs["/run"] != "exec" {
		t.Errorf("tmpfs %v", hc.Tmpfs)
	}
	if runtime.StopSignal != "SIGRTMIN+3" {
		t.Errorf("stop signal %q", runtime.StopSignal)
	}
}

func TestUOSRuntimeLabelRefusesWhatItCannotRead(t *testing.T) {
	for name, label := range map[string]string{
		"missing":        "",
		"unknown schema": `{"schema":2}`,
		"not JSON":       `caps please`,
	} {
		if _, err := parseUOSRuntime(label); err == nil {
			t.Errorf("%s: booting with half a contract instead of refusing", name)
		}
	}
}

// The wait is Docker's own verdict time, from the image's declared
// healthcheck: the 6.0.21-8 consoles (30m start, 10s interval, 20s timeout,
// 6 retries) get 33m, the 10.6.109 -sim controller (5m, 10s, 20s, 5) 7m30s.
// A zero field takes Docker's default, and an image with no healthcheck is
// refused instead of given a guess.
func TestHealthBudgetIsDockersVerdictTime(t *testing.T) {
	check := func(start, interval, timeout time.Duration, retries int) *dockerspec.DockerOCIImageConfig {
		config := &dockerspec.DockerOCIImageConfig{}
		config.Healthcheck = &dockerspec.HealthcheckConfig{
			Test:        []string{"CMD", "probe"},
			StartPeriod: start, Interval: interval, Timeout: timeout, Retries: retries,
		}
		return config
	}
	for name, tc := range map[string]struct {
		config *dockerspec.DockerOCIImageConfig
		want   time.Duration
	}{
		"UniFi OS console":  {check(30*time.Minute, 10*time.Second, 20*time.Second, 6), 33 * time.Minute},
		"standalone -sim":   {check(5*time.Minute, 10*time.Second, 20*time.Second, 5), 7*time.Minute + 30*time.Second},
		"Docker's defaults": {check(time.Minute, 0, 0, 0), 4 * time.Minute},
	} {
		if got, err := healthBudget(name, tc.config); err != nil || got != tc.want {
			t.Errorf("%s: budget = %v, %v; want %v", name, got, err, tc.want)
		}
	}

	disabled := check(0, 0, 0, 0)
	disabled.Healthcheck.Test = []string{"NONE"}
	for name, config := range map[string]*dockerspec.DockerOCIImageConfig{
		"no config":      nil,
		"no healthcheck": {},
		"disabled":       disabled,
	} {
		if got, err := healthBudget(name, config); err == nil {
			t.Errorf("%s: budget %v instead of refusing", name, got)
		}
	}
}
