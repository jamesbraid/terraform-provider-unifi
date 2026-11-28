package unifi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/go-unifi/unifi"
)

// wanApplyRecorder wraps the provider server to see what plugin-testing
// can't show: the warnings an apply returns, and the private state it hands
// core. With dropPrivate set it also discards that private state, which is
// exactly the state a provider from before the adoption flag wrote.
type wanApplyRecorder struct {
	dropPrivate bool

	mu       sync.Mutex
	warnings []*tfprotov6.Diagnostic
	dropped  [][]byte
}

func (r *wanApplyRecorder) factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"unifi": func() (tfprotov6.ProviderServer, error) {
			server, err := providerFactories["unifi"]()
			if err != nil {
				return nil, err
			}
			return &wanRecordingServer{ProviderServer: server, recorder: r}, nil
		},
	}
}

func (r *wanApplyRecorder) releaseWarning(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.warnings {
		if d.Summary == "WAN Released, Not Deleted" && strings.Contains(d.Detail, id) {
			return nil
		}
	}
	return fmt.Errorf("no \"WAN Released, Not Deleted\" warning naming %s; warnings seen: %v", id, r.warnings)
}

func (r *wanApplyRecorder) noWarnings() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.warnings) != 0 {
		return fmt.Errorf("unexpected warnings: %v", r.warnings)
	}
	return nil
}

type wanRecordingServer struct {
	tfprotov6.ProviderServer
	recorder *wanApplyRecorder
}

func (s *wanRecordingServer) ApplyResourceChange(
	ctx context.Context, req *tfprotov6.ApplyResourceChangeRequest,
) (*tfprotov6.ApplyResourceChangeResponse, error) {
	resp, err := s.ProviderServer.ApplyResourceChange(ctx, req)
	if resp == nil || req.TypeName != "unifi_wan" {
		return resp, err
	}
	s.recorder.mu.Lock()
	defer s.recorder.mu.Unlock()
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning {
			s.recorder.warnings = append(s.recorder.warnings, d)
		}
	}
	if s.recorder.dropPrivate && len(resp.Private) > 0 {
		s.recorder.dropped = append(s.recorder.dropped, resp.Private)
		resp.Private = nil
	}
	return resp, err
}

// testAccWANInGroup returns the id of the site's WAN in group, or "".
func testAccWANInGroup(t *testing.T, group string) string {
	t.Helper()
	networks, err := testAccRawDeviceClient(t).ListNetwork(context.Background(), testAccDeviceSite())
	if err != nil {
		t.Fatalf("listing networks: %v", err)
	}
	for _, n := range networks {
		if n.Purpose == unifi.PurposeWAN && n.WANNetworkGroup != nil && *n.WANNetworkGroup == group {
			return n.ID
		}
	}
	return ""
}

func testAccCaptureID(name string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not in state", name)
		}
		*id = rs.Primary.ID
		return nil
	}
}

func testAccWANStillExists(t *testing.T, id string) error {
	if _, err := testAccRawDeviceClient(t).GetNetwork(context.Background(), testAccDeviceSite(), id); err != nil {
		return fmt.Errorf("WAN %s is gone from the controller after destroy: %w", id, err)
	}
	return nil
}

func testAccWANConfig(name, group string) string {
	groupLine := ""
	if group != "" {
		groupLine = fmt.Sprintf("networkgroup = %q", group)
	}
	return fmt.Sprintf(`
resource "unifi_wan" "test" {
  name    = %q
  type    = "dhcp"
  enabled = true
  %s
}
`, name, groupLine)
}

// A unifi_wan in the "WAN" group adopts the WAN the site already has; its
// destroy must leave that WAN on the controller and say so. The 10.6.101 test
// controller allows deleting it, so before the adoption flag this test saw
// the site's primary WAN deleted.
func TestAccWANFramework_destroyReleasesAdoptedWAN(t *testing.T) {
	recorder := &wanApplyRecorder{}
	var seeded, id string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			preCheck(t)
			if seeded = testAccWANInGroup(t, "WAN"); seeded == "" {
				t.Fatal("the site has no WAN in group WAN to adopt")
			}
		},
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := testAccWANStillExists(t, id); err != nil {
				return err
			}
			return recorder.releaseWarning(id)
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-adopted"), ""),
			Check: resource.ComposeTestCheckFunc(
				testAccCaptureID("unifi_wan.test", &id),
				func(*terraform.State) error {
					if id != seeded {
						return fmt.Errorf("unifi_wan id = %s, want the adopted WAN %s", id, seeded)
					}
					return nil
				},
			),
		}},
	})
}

// A unifi_wan in a group with no WAN yet creates one, and its destroy deletes
// it as before.
func TestAccWANFramework_destroyDeletesCreatedWAN(t *testing.T) {
	recorder := &wanApplyRecorder{}
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			preCheck(t)
			if existing := testAccWANInGroup(t, "WAN2"); existing != "" {
				t.Fatalf("group WAN2 already has WAN %s; this test needs it free", existing)
			}
		},
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			_, err := testAccRawDeviceClient(t).GetNetwork(context.Background(), testAccDeviceSite(), id)
			var notFound *unifi.NotFoundError
			if !errors.As(err, &notFound) {
				return fmt.Errorf("created WAN %s should be deleted, read answered %v", id, err)
			}
			return recorder.noWarnings()
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-created"), "WAN2"),
			Check:  testAccCaptureID("unifi_wan.test", &id),
		}},
	})
}

// State from a provider that predates the adoption flag carries no private
// state. The recorder strips it from the create, so this WAN, which the
// provider did create, must still be released: nothing proves otherwise.
func TestAccWANFramework_destroyReleasesWANWithoutTheFlag(t *testing.T) {
	recorder := &wanApplyRecorder{dropPrivate: true}
	var id string
	t.Cleanup(func() {
		if id == "" {
			return
		}
		client := testAccRawDeviceClient(t)
		ctx := context.Background()
		n, err := client.GetNetwork(ctx, testAccDeviceSite(), id)
		if err != nil {
			return
		}
		if err := client.DeleteNetwork(ctx, testAccDeviceSite(), id, *n.Name); err != nil {
			t.Errorf("removing the released WAN2 %s: %v", id, err)
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			preCheck(t)
			if existing := testAccWANInGroup(t, "WAN2"); existing != "" {
				t.Fatalf("group WAN2 already has WAN %s; this test needs it free", existing)
			}
		},
		ProtoV6ProviderFactories: recorder.factories(),
		CheckDestroy: func(*terraform.State) error {
			recorder.mu.Lock()
			dropped := len(recorder.dropped)
			recorder.mu.Unlock()
			if dropped == 0 {
				return errors.New("the create returned no private state to strip, so this " +
					"test never exercised state without the flag")
			}
			if err := testAccWANStillExists(t, id); err != nil {
				return err
			}
			return recorder.releaseWarning(id)
		},
		Steps: []resource.TestStep{{
			Config: testAccWANConfig(acctest.RandomWithPrefix("tf-acc-wan-noflag"), "WAN2"),
			Check:  testAccCaptureID("unifi_wan.test", &id),
		}},
	})
}
