package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
	resource_global_config_network "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_global_config_network"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

type globalConfigNetworkKitResource struct {
	resourcekit.Resource[globalConfigNetworkKitModel, ui.GlobalConfigNetwork]
}

var (
	_ resource.Resource                = &globalConfigNetworkKitResource{}
	_ resource.ResourceWithImportState = &globalConfigNetworkKitResource{}
	_ resource.ResourceWithIdentity    = &globalConfigNetworkKitResource{}
)

func newGlobalConfigNetworkKitResource() *globalConfigNetworkKitResource {
	r := &globalConfigNetworkKitResource{}
	r.Spec = globalConfigNetworkKitSpec()
	r.SchemaSpec = globalConfigNetworkKitSchema()
	return r
}

func (r *globalConfigNetworkKitResource) Schema(
	ctx context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = resource_global_config_network.GlobalConfigNetworkResourceSchema(ctx)
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(
		ctx, timeouts.Opts{Create: true, Read: true, Update: true, Delete: true})
}

// Metadata is here, not promoted from an embedded type: descriptor_policy_test.go's
// kitServedSurfaces resolves each surface's TypeName by parsing this method.
func (r *globalConfigNetworkKitResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_global_config_network"
	resp.ResourceBehavior = resourcekit.Behavior()
}

func NewGlobalConfigNetworkResource() resource.Resource { return newGlobalConfigNetworkKitResource() }

func (r *globalConfigNetworkKitResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	client, ok := resourceClient(req.ProviderData, &resp.Diagnostics)
	if !ok {
		return
	}
	r.Spec.Backend = globalConfigNetworkKitBackend(client.ApiClient)
	r.DefaultSite = client.Site
	r.ControllerVersion = client.Version
}
