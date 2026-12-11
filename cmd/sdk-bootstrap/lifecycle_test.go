package main

import "testing"

// The wire contract names a settings section differently from its Go type,
// and two packages declare a Dashboard; the package-qualified lookup must
// keep them apart.
func TestSchemaResourcesComeFromTheWireContract(t *testing.T) {
	names, err := loadSchemaResources()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ pkg, goType, want string }{
		{settingsPackagePath, "Usg", "SettingUsg"},
		{settingsPackagePath, "Dashboard", "SettingDashboard"},
		{sdkModulePath + "unifi", "Dashboard", "Dashboard"},
		{sdkModulePath + "unifi", "Network", "Network"},
		{sdkModulePath + "unifi", "NoSuchType", ""},
	}
	for _, test := range tests {
		if got := names.lookup(test.pkg, test.goType); got != test.want {
			t.Errorf("lookup(%s, %s) = %q, want %q", test.pkg, test.goType, got, test.want)
		}
	}
}
