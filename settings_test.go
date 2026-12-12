package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEffectiveSettingsMergesUserOverrides(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("HOME", configDir)

	settingsPath, err := settingsConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	userSettings := []byte(`
[font]
size = 15

[keybindings]
"palette.switch" = "Ctrl+P"
"tab.select.9" = ""
`)
	if err := os.WriteFile(settingsPath, userSettings, 0o644); err != nil {
		t.Fatal(err)
	}

	settings, err := effectiveSettings()
	if err != nil {
		t.Fatal(err)
	}

	if settings.Font.Family == "" {
		t.Fatal("expected default font family to remain set")
	}
	if settings.Font.Size != 15 {
		t.Fatalf("expected font size override, got %v", settings.Font.Size)
	}
	if settings.Font.LineHeight != 1 {
		t.Fatalf("expected default line height, got %v", settings.Font.LineHeight)
	}
	if settings.Keybindings["palette.switch"] != "Ctrl+P" {
		t.Fatalf("expected keybinding override, got %q", settings.Keybindings["palette.switch"])
	}
	if settings.Keybindings["tab.select.9"] != "" {
		t.Fatalf("expected disabled keybinding, got %q", settings.Keybindings["tab.select.9"])
	}
}

func TestAutoLockMinutesSetting(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	path, err := settingsConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]int{"0": 0, "10": 10, "-1": 5, "9223372036854775807": 5} {
		if err := os.WriteFile(path, []byte("auto_lock_minutes = "+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, err := effectiveSettings()
		if err != nil || settings.AutoLockMinutes != want {
			t.Errorf("auto_lock_minutes = %s: got %d, error %v, want %d", value, settings.AutoLockMinutes, err, want)
		}
	}
}
