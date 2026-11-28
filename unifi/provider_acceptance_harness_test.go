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
	// The provider's own Compose lifecycle does not want the Testcontainers
	// reaper. The herder child does, and gets it back: see herderChildEnv.
	if err := os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true"); err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(
		tflogtest.RootLogger(context.Background(), os.Stdout),
	)
	defer cancel()

	logger := NewLogger(ctx)

	lane, err := controllertest.LaneFromEnv()
	if err != nil {
		panic(err)
	}
	if lane == controllertest.LaneUOS {
		console, err := controllertest.StartUOSLane(ctx, logger)
		defer func() {
			if stopErr := console.Stop(logger); stopErr != nil {
				panic(stopErr)
			}
		}()
		if err != nil {
			panic(err)
		}
		return m.Run()
	}

	controller, err := controllertest.Start(ctx, logger, "../docker-compose.yaml")
	// Stop unconditionally: Start returns a usable handle even when it fails
	// partway, and whatever it did bring up still has to come down.
	defer func() {
		if stopErr := controller.Stop(logger); stopErr != nil {
			panic(stopErr)
		}
	}()
	if err != nil {
		panic(err)
	}
	return m.Run()
}
