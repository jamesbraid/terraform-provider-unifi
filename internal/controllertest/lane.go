package controllertest

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// The acceptance suite runs in one of two lanes, one per release the SDK
// serves. The standalone lane runs the oldest release as a standalone
// Network -sim controller with the emulated device fleet. Network 11 has no
// standalone build, so the UniFi OS lane runs the newest release on a seeded
// UniFi OS console, with no device fleet.
const (
	envLane        = "UNIFI_TEST_LANE"
	LaneStandalone = "standalone"
	LaneUOS        = "uos"
)

// DefaultUOSConsoleImage is UniFi OS Server 6.0.21 with its setup completed
// and an owner seeded, running Network 11.0.104. Pinned by digest: the tag
// slides. Every UniFi OS image this package names is the same build
// (unifi-containers e016b11), so the lanes differ only in their state.
const DefaultUOSConsoleImage = "ghcr.io/jamesbraid/unifi-os-server:6.0.21-rc-seeded" +
	"@sha256:34ba50f3516b229c84900a707e59eac6df4415f893317b78eeddf18383e51170"

// The owner account the seeded console provisions. The provider authenticates
// with the console's minted API key; the login is exported only for the
// acceptance tests that build a raw client from it.
const (
	uosOwnerUser     = "admin"
	uosOwnerPassword = "admin"
)

// LaneFromEnv reads UNIFI_TEST_LANE. Unset means the standalone lane.
func LaneFromEnv() (string, error) {
	switch lane := strings.ToLower(os.Getenv(envLane)); lane {
	case "", LaneStandalone:
		return LaneStandalone, nil
	case LaneUOS:
		return LaneUOS, nil
	default:
		return "", fmt.Errorf("%s=%q names no lane; use %q or %q", envLane, lane, LaneStandalone, LaneUOS)
	}
}

// uosConsoleImage is the image the UniFi OS lane boots:
// UNIFI_TEST_UOS_IMAGE when set, the pinned seeded console otherwise.
func uosConsoleImage() string {
	if image := os.Getenv("UNIFI_TEST_UOS_IMAGE"); image != "" {
		return image
	}
	return DefaultUOSConsoleImage
}

// UOSLane is the UniFi OS lane's running console.
type UOSLane struct {
	console *UOSConsole
}

// StartUOSLane boots the seeded console, waits for its Network API to answer
// through the minted API key, checks the release it runs, and points the
// provider under test at it. Like Start, it returns a usable handle even when
// it fails partway, and the caller must call Stop.
func StartUOSLane(ctx context.Context, logger Logger) (*UOSLane, error) {
	image := uosConsoleImage()
	logger.Printf("UniFi OS console image: %s", image)
	console, err := StartUOSConsole(ctx, image)
	lane := &UOSLane{console: console}
	if err != nil {
		return lane, err
	}
	logger.Printf("UniFi OS console endpoint: %s", console.APIURL)
	credentials := apiCredentials{
		endpoint: console.APIURL,
		user:     uosOwnerUser,
		password: uosOwnerPassword,
		apiKey:   console.APIKey,
	}
	client, err := waitForAPI(ctx, logger, credentials)
	if err != nil {
		return lane, err
	}
	if err := verifyControllerVersion(logger, client.Version()); err != nil {
		return lane, err
	}
	if err := exportControllerVersion(client.Version()); err != nil {
		return lane, err
	}
	return lane, exportProviderEnv(credentials)
}

// Stop removes the console and its volumes.
func (l *UOSLane) Stop(logger Logger) error {
	if l == nil || l.console == nil {
		return nil
	}
	logger.Printf("RUNNING TEAR DOWN")
	return l.console.Stop(context.Background())
}
