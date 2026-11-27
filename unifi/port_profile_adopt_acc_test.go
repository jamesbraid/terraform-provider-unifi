package unifi

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/go-unifi/unifi"
)

// A profile created outside Terraform without dot1x_idle_timeout reads back
// with that attribute null. With a static schema default, adopting it planned
// the default and wrote 300 seconds to the controller. Adopting it must plan
// nothing and leave the controller as it was.
func TestAccPortProfileFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	created, err := client.CreatePortProfile(
		context.Background(), site, &unifi.PortProfile{Name: "tfacc-adopt-dot1x"})
	if err != nil {
		t.Fatalf("creating the profile outside Terraform: %v", err)
	}
	// Deleting twice is harmless: if the test imports the profile, its destroy
	// gets there first and this answers not found.
	t.Cleanup(func() { _ = client.DeletePortProfile(context.Background(), site, created.ID) })
	if created.Dot1XIDleTimeout != nil {
		t.Fatalf("the controller stored dot1x_idle_timeout=%d unasked; this test needs a "+
			"profile without it", *created.Dot1XIDleTimeout)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			// autoneg and lldpmed_enabled are stated because the raw create sent
			// the SDK's zero for them, and both still carry a static default.
			Config: fmt.Sprintf(`
import {
  to = unifi_port_profile.adopted
  id = %q
}

resource "unifi_port_profile" "adopted" {
  name            = "tfacc-adopt-dot1x"
  autoneg         = false
  lldpmed_enabled = false
}
`, created.ID),
			// An import block applies whatever its plan carries, so a clean plan
			// after the apply proves nothing: the default would already be
			// written. The import plan itself must change nothing.
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_port_profile.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				stored, err := client.GetPortProfile(context.Background(), site, created.ID)
				if err != nil {
					return err
				}
				if stored.Dot1XIDleTimeout != nil {
					return fmt.Errorf("adopting the profile wrote dot1x_idle_timeout=%d to the controller",
						*stored.Dot1XIDleTimeout)
				}
				return nil
			},
		}},
	})
}
