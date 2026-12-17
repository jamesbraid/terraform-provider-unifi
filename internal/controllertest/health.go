package controllertest

import (
	"context"
	"fmt"
	"time"

	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/compose"
)

// Docker's values for a healthcheck field an image leaves at zero.
const (
	dockerDefaultHealthInterval = 30 * time.Second
	dockerDefaultHealthTimeout  = 30 * time.Second
	dockerDefaultHealthRetries  = 3
)

// healthBudget is the longest Docker takes to call a container built from
// image unhealthy: its start period, then retries failing probes, each an
// interval plus a timeout. Under load a console has been seen still booting
// legitimately past a fixed 15-minute wait, so the harness waits as long as
// the image itself allows. An image with no healthcheck, or a disabled one,
// is refused: guessing a budget is what failed before.
func healthBudget(image string, config *dockerspec.DockerOCIImageConfig) (time.Duration, error) {
	if config == nil || config.Healthcheck == nil || len(config.Healthcheck.Test) == 0 ||
		config.Healthcheck.Test[0] == "NONE" {
		return 0, fmt.Errorf("%s declares no HEALTHCHECK; the harness takes its boot wait from it", image)
	}
	hc := config.Healthcheck
	interval, timeout, retries := hc.Interval, hc.Timeout, hc.Retries
	if interval <= 0 {
		interval = dockerDefaultHealthInterval
	}
	if timeout <= 0 {
		timeout = dockerDefaultHealthTimeout
	}
	if retries <= 0 {
		retries = dockerDefaultHealthRetries
	}
	return hc.StartPeriod + time.Duration(retries)*(interval+timeout), nil
}

// imageHealthBudget is healthBudget for a local image, read through Docker.
func imageHealthBudget(ctx context.Context, image string) (time.Duration, error) {
	config, err := imageConfig(ctx, image)
	if err != nil {
		return 0, err
	}
	return healthBudget(image, config)
}

// imageConfig reads a local image's config through Docker.
func imageConfig(ctx context.Context, image string) (*dockerspec.DockerOCIImageConfig, error) {
	client, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	defer client.Close()
	inspect, err := client.ImageInspect(ctx, image)
	if err != nil {
		return nil, fmt.Errorf("inspect %s (pull it first): %w", image, err)
	}
	return inspect.Config, nil
}

// healthVerdict reads one container state: ready, keep waiting, or give up.
// Start refuses an image with no healthcheck before this runs; a state with
// no health record still counts as ready, and the API probe that follows is
// the gate then.
func healthVerdict(state *container.State) (bool, error) {
	if state.Status == "exited" || state.Status == "dead" {
		return false, fmt.Errorf("controller container %s (exit %d)", state.Status, state.ExitCode)
	}
	if state.Health == nil {
		return true, nil
	}
	switch state.Health.Status {
	case "healthy":
		return true, nil
	case "unhealthy":
		return false, fmt.Errorf("controller healthcheck unhealthy after %d failing probes", state.Health.FailingStreak)
	default:
		return false, nil
	}
}

// waitForHealthy blocks until the controller's own healthcheck passes. The
// -sim image's check already proves login, the v2 API and the demo fleet, so
// nothing logs in before this returns: the controller rate-limits login
// globally, and a probe that logs in during JVM start can lock the suite out
// of the controller it is waiting for.
func waitForHealthy(ctx context.Context, logger Logger, stack compose.ComposeStack, timeout time.Duration) error {
	container, err := stack.ServiceContainer(ctx, "unifi")
	if err != nil {
		return fmt.Errorf("find the controller container: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for attempt := 1; ; attempt++ {
		state, err := container.State(ctx)
		if err != nil {
			return fmt.Errorf("inspect the controller container: %w", err)
		}
		ready, err := healthVerdict(state)
		if err != nil {
			return err
		}
		if ready {
			logger.Printf("✓ Controller healthcheck passed after %d checks, %s after the container started",
				attempt, sinceStart(state, time.Now()))
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("controller healthcheck not green within %v", timeout)
		}
		if attempt%20 == 0 {
			logger.Printf("Still waiting for the controller healthcheck (%d checks)...", attempt)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// sinceStart is how long the container has been running, the figure an
// image's start_period has to cover.
func sinceStart(state *container.State, now time.Time) string {
	started, err := time.Parse(time.RFC3339Nano, state.StartedAt)
	if err != nil {
		return "(start time unknown)"
	}
	return now.Sub(started).Round(time.Second).String()
}

// lateHealthCap bounds how long a controller marked unhealthy is kept
// running to see when it would have passed.
const lateHealthCap = 20 * time.Minute

// healthStater is the one container method measureLateHealth needs.
type healthStater interface {
	State(ctx context.Context) (*container.State, error)
}

// measureLateHealth keeps watching a controller Docker has marked unhealthy,
// until its healthcheck passes or lateHealthCap from its start. Docker keeps
// probing after the verdict and flips back to healthy on a pass. On slow
// builder disks the -sim image's first boot outlasts its start_period, and
// sizing a longer one needs the time such a boot actually takes. The run
// still fails: this only records the number.
func measureLateHealth(logger Logger, c healthStater, interval time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), lateHealthCap+time.Minute)
	defer cancel()
	for {
		state, err := c.State(ctx)
		if err != nil {
			logger.Printf("controller late-health measurement stopped: %v", err)
			return
		}
		if state.Status == "exited" || state.Status == "dead" {
			logger.Printf("controller late-health measurement stopped: container %s %s after start",
				state.Status, sinceStart(state, time.Now()))
			return
		}
		if state.Health != nil && state.Health.Status == "healthy" {
			logger.Printf("controller late-health: healthcheck first passed %s after the container started",
				sinceStart(state, time.Now()))
			return
		}
		started, err := time.Parse(time.RFC3339Nano, state.StartedAt)
		if err != nil || time.Since(started) >= lateHealthCap {
			logger.Printf("controller late-health: still not healthy %s after the container started",
				sinceStart(state, time.Now()))
			return
		}
		select {
		case <-ctx.Done():
			logger.Printf("controller late-health measurement stopped: %v", ctx.Err())
			return
		case <-time.After(interval):
		}
	}
}
