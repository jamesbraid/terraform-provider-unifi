package main

import (
	"bytes"
	"fmt"
	"text/template"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/sdkshape"
)

// singletonTemplate is the whole descriptor of a resource over an object the
// controller holds exactly one of per site: the SDK reads it by site alone
// and writes it with a masked update, and offers no create or delete. Create
// therefore adopts the stored object through the masked update, and delete
// leaves it as it is.
var singletonTemplate = template.Must(template.New("singleton").Parse(`
func {{.Stem}}KitSpec() resourcekit.Spec[{{.Model}}, {{.SDK}}] {
	return resourcekit.Spec[{{.Model}}, {{.SDK}}]{
		TypeName: "{{.Name}}",
		Subject:  "{{.Subject}}",
		IDWire:   "_id",
		New:      func() *{{.SDK}} { return &{{.SDK}}{} },
		ID:       func(m *{{.Model}}) *types.String { return &m.ID },
		Site:     func(m *{{.Model}}) *types.String { return &m.Site },
		Timeouts: func(m *{{.Model}}) *timeouts.Value { return &m.Timeouts },
		Fields:   {{.Stem}}GenFields(),
		// Seeded here as well as in {{.Stem}}KitBackend, because Configure
		// binds the real Backend and a unit test calling ToModel on an
		// unconfigured spec would otherwise dereference nil.
		Backend: resourcekit.Backend[{{.SDK}}]{
			GetID: func(s *{{.SDK}}) string { return s.ID },
			SetID: func(s *{{.SDK}}, id string) { s.ID = id },
		},
	}
}

func {{.Stem}}KitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: {{.SchemaPackage}}.{{.Pascal}}ResourceSchema,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
	}
}

// {{.Stem}}KitBackend binds the site's one {{.Struct}}. The SDK addresses it
// by site, so the id the kit hands over goes unused.
func {{.Stem}}KitBackend(client *ui.ApiClient) resourcekit.Backend[{{.SDK}}] {
	return resourcekit.Backend[{{.SDK}}]{
		CreateFields: func(
			ctx context.Context, site string, in *{{.SDK}}, fields ...string,
		) (*{{.SDK}}, error) {
			return client.Update{{.Struct}}Fields(ctx, site, in, fields...)
		},
		Read: func(ctx context.Context, site, _ string) (*{{.SDK}}, error) {
			return client.Get{{.Struct}}(ctx, site)
		},
		UpdateFields: func(
			ctx context.Context, site string, in *{{.SDK}}, fields ...string,
		) (*{{.SDK}}, error) {
			return client.Update{{.Struct}}Fields(ctx, site, in, fields...)
		},
		// The controller offers no delete; the configuration stays.
		Delete: func(context.Context, string, string) error { return nil },
		GetID:  func(s *{{.SDK}}) string { return s.ID },
		SetID:  func(s *{{.SDK}}, id string) { s.ID = id },
	}
}
`))

// renderSingleton writes the Spec/Schema/Backend trio for a site singleton.
// The shape is the SDK's, checked rather than assumed: Get and the masked
// Update exist and operate on the struct, and Create, Delete and List do not.
// An SDK that grows any of those makes the type an ordinary collection, and
// the emitter refuses until the registry says so.
func renderSingleton(
	b *bytes.Buffer, s surface, doc *mapping, sdk *sdkshape.Package, model, sdkType string,
	imports map[string]string,
) error {
	for _, verb := range []string{"Get%s", "Update%sFields"} {
		method := fmt.Sprintf(verb, doc.SDKStruct)
		if root, ok := sdk.RootFor([]string{method}); !ok || root != doc.SDKStruct {
			return fmt.Errorf("the SDK has no %s operating on %s", method, doc.SDKStruct)
		}
	}
	for _, verb := range []string{"Create", "Delete", "List"} {
		if _, ok := sdk.RootFor([]string{verb + doc.SDKStruct}); ok {
			return fmt.Errorf("the SDK has %s%s, so %s is not a site singleton", verb, doc.SDKStruct, doc.SDKStruct)
		}
	}
	members, _ := sdk.Members(doc.SDKStruct)
	if _, ok := members["_id"]; !ok {
		return fmt.Errorf("%s has no _id member to identify it by", doc.SDKStruct)
	}

	imports["context"] = "context"
	imports[goUnifiPackage] = "ui"
	imports["github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"] = "timeouts"
	schemaPackage := "resource_" + s.name
	imports["github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/"+schemaPackage] = schemaPackage

	return singletonTemplate.Execute(b, struct {
		Stem, Name, Subject, Model, SDK, Struct, Pascal, SchemaPackage string
	}{
		Stem:          lowerCamelNaive(s.name),
		Name:          s.name,
		Subject:       s.subject,
		Model:         model,
		SDK:           sdkType,
		Struct:        doc.SDKStruct,
		Pascal:        camelNaive(s.name),
		SchemaPackage: schemaPackage,
	})
}
