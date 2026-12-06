//go:build acceptance

package unifi

// Only acceptance-tagged files may import internal/controllertest: that edge
// pulls testcontainers and its whole dependency tree into every
// `go test ./unifi`, which is why it sits behind the acceptance build tag.
// This file and network11_upgrade_acc_test.go are the two.

import (
	"context"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/controllertest"
)

func runAcceptanceTests(m *testing.M) int {
	ctx, cancel := context.WithCancel(
		tflogtest.RootLogger(context.Background(), os.Stdout),
	)
	defer cancel()

	logger := NewLogger(ctx)

	lane, err := controllertest.LaneFromEnv()
	if err != nil {
		panic(err)
	}
	// Start returns a usable handle even when it fails partway, and whatever
	// it did bring up still has to come down, so stop runs either way.
	var stop func() error
	if lane == controllertest.LaneUOS {
		console, startErr := controllertest.StartUOSLane(ctx, logger)
		stop, err = func() error { return console.Stop(logger) }, startErr
	} else {
		controller, startErr := controllertest.Start(ctx, logger, "../docker-compose.yaml")
		stop, err = func() error { return controller.Stop(logger) }, startErr
	}
	if err != nil {
		if stopErr := stop(); stopErr != nil {
			logger.Printf("teardown after a failed start: %v", stopErr)
		}
		panic(err)
	}

	code := m.Run()
	// A failed teardown fails the run, but the leak check still runs: a
	// herder that had to be killed is exactly when containers remain.
	if err := stop(); err != nil {
		logger.Printf("FAIL: teardown: %v", err)
		code = 1
	}
	// After teardown, so anything found is something teardown missed.
	if err := controllertest.CheckLeaks(ctx); err != nil {
		logger.Printf("FAIL: %v", err)
		return 1
	}
	return code
}
