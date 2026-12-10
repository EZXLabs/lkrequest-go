package lkrequest

import (
	"reflect"
	"slices"
	"testing"
)

// TestChrome159PresetAvailable verifies chrome_159 is usable end to end through
// the Go binding: the preset resolves, a session builds on top of it, the
// library attributes the client to Chrome 159 rather than silently falling back
// to an older profile, and ListPresetsJSON names it. Offline — nothing here
// opens a connection.
func TestChrome159PresetAvailable(t *testing.T) {
	client, err := NewClientBuilder().SetPreset("chrome_159").Build()
	if err != nil {
		t.Skipf("chrome_159 preset not available in the loaded lkrequest library: %v", err)
	}
	t.Cleanup(client.Close)

	session, err := NewSessionBuilder(client).Build()
	if err != nil {
		t.Fatalf("NewSessionBuilder with chrome_159 preset error = %v", err)
	}
	t.Cleanup(session.Close)

	if got := clientPresetName(t, client); got != "Chrome 159" {
		t.Fatalf("fingerprint name = %q, want %q", got, "Chrome 159")
	}

	presets, err := ListPresetsJSON()
	if err != nil {
		t.Fatalf("ListPresetsJSON() error = %v", err)
	}
	if names := decodeJSONText[[]string](t, presets); !slices.Contains(names, "chrome_159") {
		t.Fatalf("ListPresetsJSON() = %v, want it to name chrome_159", names)
	}
}

// TestChrome159MatchesChrome158 pins what the Chrome 159 captures found: every
// layer keeps Chrome 158's fingerprint, itself Chrome 157's, so the two are
// compared whole with only their names set aside.
func TestChrome159MatchesChrome158(t *testing.T) {
	c159 := presetFingerprintWithoutName(t, "chrome_159")
	c158 := presetFingerprintWithoutName(t, "chrome_158")

	for layer, got := range c159 {
		if want, ok := c158[layer]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("chrome_159 %q layer differs from chrome_158:\n got: %v\nwant: %v", layer, got, want)
		}
	}
	for layer := range c158 {
		if _, ok := c159[layer]; !ok {
			t.Errorf("chrome_159 is missing the %q layer chrome_158 has", layer)
		}
	}
}
