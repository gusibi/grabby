package config

import "testing"

func TestDesktopSettingsCapabilityDefaults(t *testing.T) {
	var zero DesktopSettings
	if !zero.ServeAPI() || !zero.ServeMCP() {
		t.Fatalf("zero settings should default both capabilities on: api=%v mcp=%v", zero.ServeAPI(), zero.ServeMCP())
	}
	off := false
	on := true
	explicit := DesktopSettings{APIEnabled: &off, MCPEnabled: &on}
	if explicit.ServeAPI() || !explicit.ServeMCP() {
		t.Fatalf("explicit settings not honored: api=%v mcp=%v", explicit.ServeAPI(), explicit.ServeMCP())
	}
}

func TestSettingsCapabilityDefaultsAndUpdates(t *testing.T) {
	var zero Settings
	if !zero.ServeAPI() || !zero.ServeMCP() {
		t.Fatal("zero Settings should default both capabilities on")
	}
	zero.SetServeAPI(false)
	zero.SetServeMCP(false)
	if zero.ServeAPI() || zero.ServeMCP() {
		t.Fatal("capability updates were not applied")
	}
	if zero.ValidInternalToken("") {
		t.Fatal("empty token must never validate")
	}
	zero.SetInternalToken("abc")
	if !zero.ValidInternalToken("abc") || zero.ValidInternalToken("abd") {
		t.Fatal("internal token validation mismatch")
	}
}
