package resourcekit

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "github.com/ubiquiti-community/go-unifi/unifi"
)

func notFoundRead(t *testing.T, version, id string) *resource.ReadResponse {
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return nil, &ui.NotFoundError{}
		},
	})
	r.ControllerVersion = func() string { return version }
	return readState(t, r, id)
}

func readState(t *testing.T, r *Resource[kitModel, kitSDK], id string) *resource.ReadResponse {
	t.Helper()
	state := kitStateWith(t, kitModel{
		ID: types.StringValue(id), Site: types.StringValue("default"),
		Name: types.StringValue("probe"),
	})
	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
	return resp
}

func TestReadRefusesToDropALegacyIDOnNetwork11(t *testing.T) {
	const legacy = "0123456789abcdef01234567"
	resp := notFoundRead(t, "11.0.104", legacy)
	if !resp.Diagnostics.HasError() {
		t.Fatal("a 24-hex id that 404s on 11.x was dropped silently; the next apply " +
			"would create a duplicate of an object that was only re-keyed")
	}
	if resp.State.Raw.IsNull() {
		t.Error("state was removed alongside the error")
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	for _, want := range []string{legacy, "Kit Probe", "terraform state rm", "import"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail lacks %q:\n%s", want, detail)
		}
	}
}

func TestReadStillDropsOnOlderOrUnknownControllers(t *testing.T) {
	for _, version := range []string{"10.6.109", "", "garbage"} {
		resp := notFoundRead(t, version, "0123456789abcdef01234567")
		if resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
			t.Errorf("version %q: want the pre-11 removal, got %v", version, resp.Diagnostics)
		}
	}
}

func TestReadStillDropsAUUIDOnNetwork11(t *testing.T) {
	// A UUID id that 404s was really deleted: the re-keying is already behind it.
	resp := notFoundRead(t, "11.0.104", "3f2b6c1e-8d4a-4b7e-9c2f-0a1b2c3d4e5f")
	if resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
		t.Errorf("want removal, got %v", resp.Diagnostics)
	}
}

func TestReadDropsWhenNoVersionSourceIsWired(t *testing.T) {
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return nil, &ui.NotFoundError{}
		},
	})
	resp := readState(t, r, "0123456789abcdef01234567")
	if resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
		t.Errorf("want removal, got %v", resp.Diagnostics)
	}
}
