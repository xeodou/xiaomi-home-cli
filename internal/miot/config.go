package miot

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultRegion      = "cn"
	DefaultRedirectURI = "https://127.0.0.1:8000/login_redirect"
	MijiaTechRedirect  = "https://mico.api.mijia.tech/login_redirect"
)

type Config struct {
	Version       int                    `json:"version"`
	Region        string                 `json:"region"`
	RedirectURI   string                 `json:"redirect_uri"`
	UUID          string                 `json:"uuid"`
	RTSPBase      string                 `json:"rtsp_base,omitempty"`
	LastAuthState string                 `json:"last_auth_state,omitempty"`
	OAuth         *OAuthInfo             `json:"oauth,omitempty"`
	Devices       map[string]DeviceInfo    `json:"devices,omitempty"`
	Specs         map[string]SpecInstance  `json:"specs,omitempty"`
}

func DefaultConfigPath() string {
	if v := os.Getenv("XIAOMI_HOME_CONFIG"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".xiaomi-home-cli.json"
	}
	return filepath.Join(home, ".config", "xiaomi-home-cli", "config.json")
}

func LoadConfig(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := &Config{
				Version:     1,
				Region:      DefaultRegion,
				RedirectURI: DefaultRedirectURI,
			}
			if err := cfg.EnsureUUID(); err != nil {
				return nil, err
			}
			return cfg, nil
		}
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}
	cfg.RedirectURI = normalizeRedirectURI(cfg.RedirectURI)
	if err := cfg.EnsureUUID(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func SaveConfig(path string, cfg *Config) error {
	if path == "" {
		path = DefaultConfigPath()
	}
	if err := cfg.EnsureUUID(); err != nil {
		return err
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}
	cfg.RedirectURI = normalizeRedirectURI(cfg.RedirectURI)
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func (c *Config) EnsureUUID() error {
	if c.UUID != "" {
		return nil
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	c.UUID = hex.EncodeToString(buf)
	return nil
}

func normalizeRedirectURI(raw string) string {
	raw = strings.TrimSpace(raw)
	switch raw {
	case "":
		return DefaultRedirectURI
	case "http://127.0.0.1:8000/callback":
		return DefaultRedirectURI
	case "http://127.0.0.1:8788/callback":
		return DefaultRedirectURI
	}
	parsed, err := url.Parse(raw)
	if err == nil && strings.HasSuffix(parsed.Path, "/miot/xiaomi_home_callback") {
		return DefaultRedirectURI
	}
	return raw
}
