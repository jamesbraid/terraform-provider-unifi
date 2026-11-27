package controllertest

import (
	"slices"
	"testing"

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
