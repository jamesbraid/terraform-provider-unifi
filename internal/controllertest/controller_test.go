package controllertest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ubiquiti-community/go-unifi/unifi"
)

// fakeLogger records every Printf call so tests can assert on what a run
// would have logged.
type fakeLogger struct {
	lines []string
}

func (f *fakeLogger) Printf(format string, v ...any) {
	f.lines = append(f.lines, fmt.Sprintf(format, v...))
}

func TestRemoveControllerImagesIsOptIn(t *testing.T) {
	t.Setenv(envRemoveControllerImages, "")
	if removeControllerImages() {
		t.Fatal("controller images are removed without an explicit opt-in")
	}

	t.Setenv(envRemoveControllerImages, "true")
	if !removeControllerImages() {
		t.Fatal("controller images are preserved after explicit removal opt-in")
	}
}

func TestComposeControllerImageComesFromTheHarnessNotALiteral(t *testing.T) {
	data, err := os.ReadFile("../../docker-compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	contents := string(data)
	if !strings.Contains(contents, "${UNIFI_TEST_CONTROLLER_IMAGE:?") {
		t.Error("docker-compose.yaml must require UNIFI_TEST_CONTROLLER_IMAGE (the harness sets it from unifi.FloorVersion); a :- default would let a literal version drift from the SDK")
	}
	if regexp.MustCompile(`unifi-network:[0-9]+\.[0-9]+\.[0-9]+`).MatchString(contents) {
		t.Error("docker-compose.yaml names a controller version literally; the SDK owns that fact")
	}
	if !strings.Contains(contents, "${UNIFI_TEST_CONTROLLER_PULL_POLICY:-missing}") {
		t.Error("docker-compose.yaml must keep the offline-friendly pull policy")
	}
}

func TestEffectiveControllerImageHonoursTheOverride(t *testing.T) {
	t.Setenv("UNIFI_TEST_CONTROLLER_IMAGE", "example.invalid/unifi:pinned")
	if got := effectiveControllerImage(); got != "example.invalid/unifi:pinned" {
		t.Errorf("with an override set, effectiveControllerImage() = %q, want the override", got)
	}
	t.Setenv("UNIFI_TEST_CONTROLLER_IMAGE", "")
	if got, want := effectiveControllerImage(), DefaultControllerImage(); got != want {
		t.Errorf("with no override, effectiveControllerImage() = %q, want %q", got, want)
	}
}

func TestDefaultControllerImageTracksTheSDK(t *testing.T) {
	got := DefaultControllerImage()
	want := regexp.MustCompile(`^ghcr\.io/jamesbraid/unifi-network:` + regexp.QuoteMeta(unifi.FloorVersion) + `-sim@sha256:[0-9a-f]{64}$`)
	if !want.MatchString(got) {
		t.Errorf("DefaultControllerImage() = %q, want the %s -sim tag pinned by digest", got, unifi.FloorVersion)
	}
}

func TestDefaultControllerImageRefusesAnUnpinnedFloor(t *testing.T) {
	saved := controllerImageDigests
	t.Cleanup(func() { controllerImageDigests = saved })
	controllerImageDigests = map[string]string{}
	defer func() {
		if recover() == nil {
			t.Error("DefaultControllerImage() returned an image for a floor release with no pinned digest")
		}
	}()
	DefaultControllerImage()
}

// TestComposeEnv guards the collision fixed after Task 5 shipped: WithOsEnv
// already forwards an exported UNIFI_TEST_CONTROLLER_IMAGE into compose's
// environment, and WithEnv errors if asked to set a key already there, so
// composeEnv must back off rather than restate the override.
func TestComposeEnv(t *testing.T) {
	want := map[string]string{"UNIFI_TEST_CONTROLLER_IMAGE": DefaultControllerImage()}
	cases := map[string]struct {
		envValue string
		want     map[string]string
	}{
		"unset fills the default for WithOsEnv to carry":                 {envValue: "", want: want},
		"an explicit override is left for WithOsEnv alone, not restated": {envValue: "example.test/pinned:1", want: nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("UNIFI_TEST_CONTROLLER_IMAGE", tc.envValue)
			if got := composeEnv(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("composeEnv() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestComposePublishesControllerOnEphemeralHostPort(t *testing.T) {
	data, err := os.ReadFile("../../docker-compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	contents := string(data)
	if !strings.Contains(contents, `- "0:8443"`) {
		t.Fatal("docker-compose.yaml does not allocate an ephemeral API port")
	}
	if strings.Contains(contents, "- 8443:8443") {
		t.Fatal("docker-compose.yaml still reserves host port 8443")
	}
}

// TestVerifyControllerVersion guards the rider a sibling project's incident
// motivated: a container published under the right tag is not proof it runs
// the release that tag names. The image tags derive from the SDK's pins and
// cannot drift on their own, but nothing before this checked that the booted
// controller's own report lies within the releases the SDK serves.
func TestVerifyControllerVersion(t *testing.T) {
	for _, served := range []string{unifi.FloorVersion, unifi.UnifiVersion} {
		t.Run("served release "+served, func(t *testing.T) {
			logger := &fakeLogger{}
			if err := verifyControllerVersion(logger, served); err != nil {
				t.Fatalf("verifyControllerVersion() = %v, want nil for a served release", err)
			}
			if len(logger.lines) != 1 || !strings.Contains(logger.lines[0], served) {
				t.Errorf("verifyControllerVersion() logged %v, want one line naming %q", logger.lines, served)
			}
		})
	}

	for _, outside := range []string{"1.2.3", "99.0.0", "10.x.1"} {
		t.Run("release outside the SDK's span "+outside, func(t *testing.T) {
			logger := &fakeLogger{}
			err := verifyControllerVersion(logger, outside)
			if err == nil {
				t.Fatal("verifyControllerVersion() = nil, want an error for a release the SDK does not serve")
			}
			for _, named := range []string{outside, unifi.FloorVersion, unifi.UnifiVersion} {
				if !strings.Contains(err.Error(), named) {
					t.Errorf("verifyControllerVersion() error = %q, want it to name %q", err, named)
				}
			}
			if strings.Contains(err.Error(), "tag") {
				t.Errorf("verifyControllerVersion() error = %q blames the image tag, which the gate never compares", err)
			}
		})
	}

	// The error says which side of the span the release falls on, so a newer
	// console is not mistaken for a mislabelled image.
	for release, want := range map[string]string{"99.0.0": "newer than", "1.2.3": "older than", "10.x.1": "not a release number"} {
		t.Run("direction for "+release, func(t *testing.T) {
			err := verifyControllerVersion(&fakeLogger{}, release)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("verifyControllerVersion(%q) error = %v, want it to say %q", release, err, want)
			}
		})
	}

	t.Run("empty report counts as a mismatch", func(t *testing.T) {
		logger := &fakeLogger{}
		if err := verifyControllerVersion(logger, ""); err == nil {
			t.Fatal("verifyControllerVersion() = nil, want an error when the controller reported no version")
		}
	})
}

func TestReleaseInRangeComparesNumerically(t *testing.T) {
	for _, testCase := range []struct {
		release string
		want    bool
	}{
		{"10.6.109", true},
		{"10.10.0", true}, // 10 > 6 numerically, though "1" < "6" as text
		{"11.0.104", true},
		{"10.6.108", false},
		{"11.0.105", false},
		{"9.99.999", false},
	} {
		if got := releaseInRange(testCase.release, "10.6.109", "11.0.104"); got != testCase.want {
			t.Errorf("releaseInRange(%q) = %t, want %t", testCase.release, got, testCase.want)
		}
	}
}

func TestStopToleratesTheNilControllerAFailedStartReturns(t *testing.T) {
	var c *Controller
	if err := c.Stop(&fakeLogger{}); err != nil {
		t.Errorf("Stop on a nil controller = %v, want nil so the start error is the one reported", err)
	}
}

func TestDefaultWANCarriesALoadBalanceTypeOnlyWhereRequired(t *testing.T) {
	for version, want := range map[string]string{"10.6.109": "", "11.0.104": "failover-only"} {
		got := ""
		if wan := defaultWAN(version); wan.WANLoadBalanceType != nil {
			got = *wan.WANLoadBalanceType
		}
		if got != want {
			t.Errorf("defaultWAN(%q) load balance type %q, want %q", version, got, want)
		}
	}
}

// TestHarnessClientMigratesAStandaloneController drives the client Start
// migrates with against a standalone controller behind a self-signed
// certificate: the migration must ride that client's session and path style,
// with no second login.
func TestHarnessClientMigratesAStandaloneController(t *testing.T) {
	var logins, migrates int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/":
			http.Redirect(w, r, "/manage", http.StatusFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/login":
			logins++
			http.SetCookie(w, &http.Cookie{Name: "unifises", Value: "session", Path: "/"})
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok"},"data":[]}`))
		case r.URL.Path == "/status":
			_, _ = w.Write([]byte(`{"meta":{"rc":"ok","server_version":"10.6.109"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2/api/site/default/firewall/migrate":
			if _, err := r.Cookie("unifises"); err != nil {
				t.Errorf("migrate carried no session cookie")
			}
			migrates++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/api/site/default/firewall/zone":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"_id":"z1","name":"Internal","zone_key":"internal"}]`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	client, err := newAPIClient(context.Background(), apiCredentials{
		endpoint: server.URL, user: controllerUser, password: controllerPassword,
	})
	if err != nil {
		t.Fatalf("newAPIClient: %v", err)
	}
	if _, err := client.MigrateZoneBasedFirewall(context.Background(), "default"); err != nil {
		t.Fatalf("MigrateZoneBasedFirewall: %v", err)
	}
	if migrates != 1 || logins != 1 {
		t.Errorf("migrates = %d, logins = %d, want one each", migrates, logins)
	}
}
