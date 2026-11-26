package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// A kit resource's Read moves the identity when the controller hands back an
// object under a new id (Network 11's re-keying). The framework refuses that
// change on refresh unless the surface declares its identity mutable.
func TestEveryIdentifiedResourceDeclaresAMutableIdentity(t *testing.T) {
	ctx := context.Background()
	p := &unifiProvider{}
	checked := 0
	for _, newResource := range p.Resources(ctx) {
		r := newResource()
		if _, ok := r.(resource.ResourceWithIdentity); !ok {
			continue
		}
		var resp resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "unifi"}, &resp)
		checked++
		if !resp.ResourceBehavior.MutableIdentity {
			t.Errorf("%s has an identity but does not declare it mutable", resp.TypeName)
		}
	}
	if checked == 0 {
		t.Fatal("no resource with an identity was found, so nothing was checked")
	}
	t.Logf("checked %d resources", checked)
}
