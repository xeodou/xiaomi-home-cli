package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xiaomi-home-cli/internal/miot"
)

func TestRunHomesHelpDoesNotRequireAuth(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := runHomes([]string{"-h"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runHomes help returned %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "Usage of homes:") {
		t.Fatalf("expected homes help output, got %q", stderr.String())
	}
}

func TestResolveDeviceAmbiguousWithoutFirst(t *testing.T) {
	devices := map[string]miot.DeviceInfo{
		"did-1": {DID: "did-1", Name: "Lamp", RoomName: "Living"},
		"did-2": {DID: "did-2", Name: "Lamp", RoomName: "Bedroom"},
	}
	name := "Lamp"
	share := true

	_, err := resolveDevice(devices, deviceSelector{
		name:  &name,
		share: &share,
	})
	if err == nil {
		t.Fatal("expected ambiguity error")
	}
}

func TestExtractGlobalFlags(t *testing.T) {
	args, jsonErrors := extractGlobalFlags([]string{"--json-errors", "scene", "list"})
	if !jsonErrors {
		t.Fatal("expected jsonErrors to be true")
	}
	if len(args) != 2 || args[0] != "scene" || args[1] != "list" {
		t.Fatalf("unexpected args: %#v", args)
	}
}

func TestRunSpecHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := Run([]string{"device", "spec", "-h"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(device spec -h) returned %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "Usage of spec:") {
		t.Fatalf("expected spec help output, got %q", stderr.String())
	}
}

func TestRunConfigSetHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := Run([]string{"config", "set", "-h"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(config set -h) returned %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "Usage of config-set:") {
		t.Fatalf("expected config-set help output, got %q", stderr.String())
	}
}

func TestRunConfigSetUpdatesRegion(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := &miot.Config{
		Version:     1,
		Region:      "cn",
		RedirectURI: miot.DefaultRedirectURI,
	}
	if err := cfg.EnsureUUID(); err != nil {
		t.Fatalf("EnsureUUID: %v", err)
	}
	if err := miot.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run([]string{"config", "set", "--config", cfgPath, "--region", "us"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(config set --region) returned %d, stderr=%q", code, stderr.String())
	}

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var updated miot.Config
	if err := json.Unmarshal(data, &updated); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if updated.Region != "us" {
		t.Fatalf("config region = %q, want %q", updated.Region, "us")
	}
}

func TestTopLevelHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run([]string{"help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(help) returned %d", code)
	}
	out := stdout.String()
	for _, domain := range []string{"auth", "device", "home", "scene", "prop", "action", "config"} {
		if !strings.Contains(out, domain) {
			t.Errorf("help output missing domain %q", domain)
		}
	}
}

func TestDeviceHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run([]string{"device", "help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("Run(device help) returned %d", code)
	}
	out := stdout.String()
	for _, sub := range []string{"list", "info", "spec", "scan", "camera"} {
		if !strings.Contains(out, sub) {
			t.Errorf("device help missing subcommand %q", sub)
		}
	}
}
