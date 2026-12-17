package controllertest

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestHealthVerdict(t *testing.T) {
	cases := map[string]struct {
		state   *container.State
		ready   bool
		wantErr bool
	}{
		"no healthcheck declared is ready (nothing to wait on)": {state: &container.State{Running: true}, ready: true},
		"starting is not ready":                                 {state: &container.State{Running: true, Health: &container.Health{Status: "starting"}}},
		"healthy is ready":                                      {state: &container.State{Running: true, Health: &container.Health{Status: "healthy"}}, ready: true},
		"unhealthy is an error, not a wait":                     {state: &container.State{Running: true, Health: &container.Health{Status: "unhealthy", FailingStreak: 3}}, wantErr: true},
		"a container that exited is an error":                   {state: &container.State{Status: "exited", ExitCode: 137}, wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ready, err := healthVerdict(tc.state)
			if (err != nil) != tc.wantErr {
				t.Fatalf("healthVerdict() error = %v, wantErr %t", err, tc.wantErr)
			}
			if ready != tc.ready {
				t.Errorf("healthVerdict() ready = %t, want %t", ready, tc.ready)
			}
		})
	}
}

type fakeHealthStater struct{ states []*container.State }

func (f *fakeHealthStater) State(context.Context) (*container.State, error) {
	s := f.states[0]
	if len(f.states) > 1 {
		f.states = f.states[1:]
	}
	return s, nil
}

func TestMeasureLateHealthReportsWhenAnUnhealthyControllerFirstPasses(t *testing.T) {
	started := time.Now().Add(-7 * time.Minute).Format(time.RFC3339Nano)
	c := &fakeHealthStater{states: []*container.State{
		{Status: "running", StartedAt: started, Health: &container.Health{Status: "unhealthy"}},
		{Status: "running", StartedAt: started, Health: &container.Health{Status: "unhealthy"}},
		{Status: "running", StartedAt: started, Health: &container.Health{Status: "healthy"}},
	}}
	logger := &fakeLogger{}
	measureLateHealth(logger, c, time.Millisecond)
	text := strings.Join(logger.lines, "\n")
	if !strings.Contains(text, "healthcheck first passed 7m0s after the container started") {
		t.Errorf("got:\n%s", text)
	}
}

func TestMeasureLateHealthGivesUpAtTheCap(t *testing.T) {
	started := time.Now().Add(-lateHealthCap - time.Minute).Format(time.RFC3339Nano)
	c := &fakeHealthStater{states: []*container.State{
		{Status: "running", StartedAt: started, Health: &container.Health{Status: "unhealthy"}},
	}}
	logger := &fakeLogger{}
	measureLateHealth(logger, c, time.Millisecond)
	if text := strings.Join(logger.lines, "\n"); !strings.Contains(text, "still not healthy 21m0s after the container started") {
		t.Errorf("got:\n%s", text)
	}
}

func TestMeasureLateHealthStopsWhenTheContainerExits(t *testing.T) {
	c := &fakeHealthStater{states: []*container.State{
		{Status: "exited", StartedAt: time.Now().Format(time.RFC3339Nano)},
	}}
	logger := &fakeLogger{}
	measureLateHealth(logger, c, time.Millisecond)
	if text := strings.Join(logger.lines, "\n"); !strings.Contains(text, "container exited") {
		t.Errorf("got:\n%s", text)
	}
}
