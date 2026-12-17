package controllertest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// DefaultUOSUpgradeImage is UniFi OS Server 6.0.24 seeded on Network
// 10.6.109 with 11.1.61 staged for an offline in-place upgrade. Pinned by
// digest: the tag slides.
const DefaultUOSUpgradeImage = "ghcr.io/oddparts/unifi-os-server:11.1.61-uos6.0.24-upgrade" +
	"@sha256:8daca7ad434b30487857389b4667c1a93b5cc5f0a74fc326c3cbeb86c1f5d3df"

const (
	uosConsolePort  = "443/tcp"
	uosReadyPort    = "9099/tcp"
	uosAPIKeyPath   = "/unifi/api-key"
	uosIDMapping    = "/unifi/id-mapping.json"
	uosRuntimeLabel = "org.unifi-containers.runtime"
)

// uosRuntime is the runtime contract the image publishes in its
// org.unifi-containers.runtime label (schema 1). Reading it rather than
// copying it keeps the capability list owned by the image that needs it.
type uosRuntime struct {
	Schema      int                         `json:"schema"`
	CapDrop     []string                    `json:"cap_drop"`
	CapAdd      []string                    `json:"cap_add"`
	SecurityOpt []string                    `json:"security_opt"`
	Cgroupns    string                      `json:"cgroupns"`
	Volumes     map[string]uosRuntimeVolume `json:"volumes"`
	Tmpfs       map[string]string           `json:"tmpfs"`
	StopSignal  string                      `json:"stop_signal"`
}

type uosRuntimeVolume struct {
	Bind string `json:"bind"`
	Mode string `json:"mode"`
}

// parseUOSRuntime decodes the label, refusing a schema this code does not
// know rather than booting with half a contract.
func parseUOSRuntime(label string) (uosRuntime, error) {
	if label == "" {
		return uosRuntime{}, fmt.Errorf("image has no %s label", uosRuntimeLabel)
	}
	var runtime uosRuntime
	if err := json.Unmarshal([]byte(label), &runtime); err != nil {
		return uosRuntime{}, fmt.Errorf("decode %s: %w", uosRuntimeLabel, err)
	}
	if runtime.Schema != 1 {
		return uosRuntime{}, fmt.Errorf("%s schema %d is not supported", uosRuntimeLabel, runtime.Schema)
	}
	return runtime, nil
}

// apply writes the contract onto a host config.
func (r uosRuntime) apply(hc *container.HostConfig) {
	hc.CapDrop = append(hc.CapDrop, r.CapDrop...)
	hc.CapAdd = append(hc.CapAdd, r.CapAdd...)
	hc.SecurityOpt = append(hc.SecurityOpt, r.SecurityOpt...)
	if r.Cgroupns != "" {
		hc.CgroupnsMode = container.CgroupnsMode(r.Cgroupns)
	}
	for host, volume := range r.Volumes {
		hc.Binds = append(hc.Binds, host+":"+volume.Bind+":"+volume.Mode)
	}
	if len(r.Tmpfs) > 0 {
		hc.Tmpfs = map[string]string{}
		for path, options := range r.Tmpfs {
			hc.Tmpfs[path] = options
		}
	}
}

// IDMapping is one row of the migrator's own old-to-new id table.
type IDMapping struct {
	Type   string `json:"type"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// UOSConsole is a running UniFi OS console. The upgrade image starts on
// Network 10.6.109 and can be upgraded in place to 11.1.61; the seeded image
// starts on 11.1.61.
type UOSConsole struct {
	container testcontainers.Container
	// APIURL is the console root the provider is pointed at; it changes if a
	// restart moves the published port.
	APIURL string
	APIKey string
}

// UOSStartupBudget is how long Docker takes to give its verdict on image's
// health (see healthBudget). A test that boots a console sizes its context as
// this plus its own work, so the boot never eats the work's time. The image
// must already be pulled.
func UOSStartupBudget(ctx context.Context, image string) (time.Duration, error) {
	return imageHealthBudget(ctx, image)
}

// StartUOSConsole boots image with the runtime contract from its label, plus
// container=docker: without it systemd sees no virtualisation and remounts /
// read-only on shutdown, and the next boot dies with EROFS. Readiness is the
// image's /readyz, not Docker's health log, which can carry a stale failing
// probe across a restart. Polling it from container start is safe from
// 6.0.21-6: before an owner exists a probe makes no login, so it cannot trip
// the console's login rate limit.
func StartUOSConsole(ctx context.Context, image string) (*UOSConsole, error) {
	client, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	defer client.Close()
	inspect, err := client.ImageInspect(ctx, image)
	if err != nil {
		return nil, fmt.Errorf("inspect %s (pull it first): %w", image, err)
	}
	runtime, err := parseUOSRuntime(inspect.Config.Labels[uosRuntimeLabel])
	if err != nil {
		return nil, err
	}
	startup, err := healthBudget(image, inspect.Config)
	if err != nil {
		return nil, err
	}
	stopSignal := runtime.StopSignal
	early := &uosBootSnapshot{}
	booted := make(chan struct{})
	defer close(booted)
	req := testcontainers.ContainerRequest{
		LifecycleHooks: []testcontainers.ContainerLifecycleHooks{{
			PostCreates: []testcontainers.ContainerHook{func(_ context.Context, c testcontainers.Container) error {
				go early.captureEarly(c, uosEarlyProcessDelay, booted)
				return nil
			}},
		}},
		Image:        image,
		ExposedPorts: []string{uosConsolePort, uosReadyPort},
		Env:          map[string]string{"container": "docker"},
		WaitingFor:   wait.ForHTTP("/readyz").WithPort(uosReadyPort).WithStartupTimeout(startup),
		HostConfigModifier: func(hc *container.HostConfig) {
			runtime.apply(hc)
		},
		ConfigModifier: func(config *container.Config) {
			config.StopSignal = stopSignal
		},
	}
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req, Started: true,
	})
	console := &UOSConsole{container: c}
	if err != nil {
		if c != nil {
			writeUOSBootDiagnostics(os.Stderr, c, early.get())
		}
		return console, fmt.Errorf("start %s: %w", image, err)
	}
	if err := console.refresh(ctx); err != nil {
		return console, err
	}
	return console, nil
}

// refresh re-reads the published console port and the API key.
func (u *UOSConsole) refresh(ctx context.Context) error {
	host, err := u.container.Host(ctx)
	if err != nil {
		return err
	}
	port, err := u.container.MappedPort(ctx, uosConsolePort)
	if err != nil {
		return err
	}
	u.APIURL = fmt.Sprintf("https://%s:%s", host, port.Port())
	// /readyz can answer before the console has written its API key, so the
	// key is waited for rather than read once.
	deadline := time.Now().Add(5 * time.Minute)
	for {
		key, err := u.readFile(ctx, uosAPIKeyPath)
		if u.APIKey = strings.TrimSpace(key); err == nil && u.APIKey != "" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no API key at %s after 5 minutes: %v", uosAPIKeyPath, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (u *UOSConsole) readFile(ctx context.Context, path string) (string, error) {
	rc, err := u.container.CopyFileFromContainer(ctx, path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(raw), nil
}

// Upgrade runs the image's offline in-place upgrade to the staged Network
// release and re-reads the console's port and API key. The upgrade command
// returns 0 only once the migrator has stamped the new release and the new
// application is serving, so its exit status is the readiness signal.
// /readyz is not: its markers latch for the container's life and survive an
// in-place upgrade, so it answers 200 before, during and after the
// migration.
func (u *UOSConsole) Upgrade(ctx context.Context) error {
	code, out, err := u.container.Exec(ctx, []string{"python3", "-m", "unifi_runtime.upgrade"})
	if err != nil {
		return fmt.Errorf("run the upgrade: %w", err)
	}
	if code != 0 {
		output, _ := io.ReadAll(out)
		return fmt.Errorf("upgrade exited %d: %s", code, output)
	}
	return u.refresh(ctx)
}

// IDMapping returns the migrator's old-to-new id table the upgrade wrote.
func (u *UOSConsole) IDMapping(ctx context.Context) ([]IDMapping, error) {
	raw, err := u.readFile(ctx, uosIDMapping)
	if err != nil {
		return nil, err
	}
	var rows []IDMapping
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, fmt.Errorf("decode %s: %w", uosIDMapping, err)
	}
	return rows, nil
}

// Stop removes the console and its anonymous volumes: each one is a few GB,
// and leaked volumes filled the shared VM's disk once already.
func (u *UOSConsole) Stop(ctx context.Context) error {
	if u == nil || u.container == nil {
		return nil
	}
	writeUOSSeedLines(os.Stderr, u.container)
	return u.container.Terminate(ctx)
}
