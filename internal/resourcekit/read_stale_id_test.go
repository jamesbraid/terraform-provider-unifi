package resourcekit

import (
	"context"
	"errors"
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
		if version != "10.6.109" && resp.Diagnostics.WarningsCount() == 0 {
			t.Errorf("version %q: an unknown version should warn", version)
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

// listingRead is a not-found Read on a controller whose version lookup came
// back empty, as it does when the SDK's sysinfo fallback fails on a console.
func listingRead(t *testing.T, version string, list func(context.Context, string) ([]kitSDK, error)) (*resource.ReadResponse, *int) {
	t.Helper()
	calls := 0
	r := kitResource(Backend[kitSDK]{
		Read: func(context.Context, string, string) (*kitSDK, error) {
			return nil, &ui.NotFoundError{}
		},
		List: func(ctx context.Context, site string) ([]kitSDK, error) {
			calls++
			return list(ctx, site)
		},
	})
	r.ControllerVersion = func() string { return version }
	return readState(t, r, "0123456789abcdef01234567"), &calls
}

func TestReadRefusesToDropWhenTheVersionIsUnknownButTheCollectionIsRekeyed(t *testing.T) {
	resp, _ := listingRead(t, "", func(context.Context, string) ([]kitSDK, error) {
		return []kitSDK{{ID: "3f2b6c1e-8d4a-4b7e-9c2f-0a1b2c3d4e5f"}}, nil
	})
	if !resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		t.Fatalf("a UUID in the collection means Network 11; want an error and kept "+
			"state, got %v", resp.Diagnostics)
	}
}

func TestReadKeepsStateWhenTheVersionIsUnknownAndTheListingFails(t *testing.T) {
	resp, _ := listingRead(t, "", func(context.Context, string) ([]kitSDK, error) {
		return nil, errors.New("connection reset")
	})
	if !resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		t.Fatalf("an undecidable not-found must keep state, got %v", resp.Diagnostics)
	}
}

func TestReadDropsWithAWarningWhenTheUnknownVersionCollectionIsPre11(t *testing.T) {
	resp, _ := listingRead(t, "", func(context.Context, string) ([]kitSDK, error) {
		return []kitSDK{{ID: "89abcdef0123456789abcdef"}}, nil
	})
	if resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
		t.Fatalf("want removal, got %v", resp.Diagnostics)
	}
	if resp.Diagnostics.WarningsCount() == 0 {
		t.Error("an unknown version should say so")
	}
}

func TestReadDoesNotListWhenTheVersionIsKnown(t *testing.T) {
	for _, version := range []string{"10.6.109", "11.0.104"} {
		_, calls := listingRead(t, version, func(context.Context, string) ([]kitSDK, error) {
			return nil, errors.New("listed")
		})
		if *calls != 0 {
			t.Errorf("version %q: listed %d times", version, *calls)
		}
	}
}

// The summary is matched verbatim by ubitofu's rekey command, so it is pinned
// as a literal here: renaming StaleIDSummary must fail this test. The
// undecidable case must not share it, or rekey would treat a failed listing
// as a re-key.
func TestStaleIDSummaryIsAContract(t *testing.T) {
	const want = "Stale Pre-Network-11 ID"
	summaries := func(resp *resource.ReadResponse) []string {
		var out []string
		for _, d := range resp.Diagnostics.Errors() {
			out = append(out, d.Summary())
		}
		return out
	}
	byVersion := notFoundRead(t, "11.0.104", "0123456789abcdef01234567")
	byListing, _ := listingRead(t, "", func(context.Context, string) ([]kitSDK, error) {
		return []kitSDK{{ID: "3f2b6c1e-8d4a-4b7e-9c2f-0a1b2c3d4e5f"}}, nil
	})
	for name, resp := range map[string]*resource.ReadResponse{
		"known version": byVersion, "UUID in the collection": byListing,
	} {
		if got := summaries(resp); len(got) != 1 || got[0] != want {
			t.Errorf("%s: summaries = %q, want exactly [%q]", name, got, want)
		}
	}
	failed, _ := listingRead(t, "", func(context.Context, string) ([]kitSDK, error) {
		return nil, errors.New("connection reset")
	})
	for _, got := range summaries(failed) {
		if got == want {
			t.Errorf("a failed listing reported %q; rekey would treat it as stale", want)
		}
	}
}
