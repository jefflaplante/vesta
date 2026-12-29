package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Token      string `yaml:"token"`
	Device     string `yaml:"device"`
	LocalURL   string `yaml:"local_url"`   // e.g., "192.168.1.100:7000"
	LocalToken string `yaml:"local_token"` // Local API key
	APIMode    string `yaml:"api_mode"`    // "cloud" (default), "local" or "fake"
	// Timezone is the IANA zone schedules and quiet hours are read in.
	// Empty means the machine's local zone.
	Timezone string `yaml:"timezone,omitempty"`
	// Dir is the state directory. Empty means VESTA_DIR, else
	// ~/.local/share/vesta.
	Dir string `yaml:"dir,omitempty"`
	// OwnerName is what the owner is called where the household reads it
	// too (VESTA_OWNER_NAME). Empty means "You".
	OwnerName string `yaml:"owner_name,omitempty"`

	// TokenFrom, LocalTokenFrom, LocalURLFrom and APIModeFrom say where
	// Load took each value from: "$NAME" for an environment variable,
	// "config file", "default", or "" for one that is not set. For the
	// paths report; never saved.
	TokenFrom      string `yaml:"-"`
	LocalTokenFrom string `yaml:"-"`
	LocalURLFrom   string `yaml:"-"`
	APIModeFrom    string `yaml:"-"`
}

const (
	DeviceNote     = "note"
	DeviceFlagship = "flagship"
	APIModeCloud   = "cloud"
	APIModeLocal   = "local"
	// APIModeFake keeps the board in a JSON file in the state directory.
	// Nothing leaves the machine: tests and sandbox installs use it.
	APIModeFake = "fake"
)

var configDir string
var configFile string

func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}
	configDir = filepath.Join(home, ".config", "vesta")
	configFile = filepath.Join(configDir, "config.yaml")
}

// paths returns the config file and its directory. VESTA_CONFIG names
// another file (tests, sandbox installs).
func paths() (file, dir string) {
	if p := os.Getenv("VESTA_CONFIG"); p != "" {
		return p, filepath.Dir(p)
	}
	return configFile, configDir
}

// File returns the config file in effect and what chose it.
func File() (file, source string) {
	if p := os.Getenv("VESTA_CONFIG"); p != "" {
		return p, "$VESTA_CONFIG"
	}
	return configFile, "default (no $VESTA_CONFIG)"
}

// DefaultStateDir is the state directory when nothing names another.
func DefaultStateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".local", "share", "vesta")
}

// StateDir returns the directory vesta keeps its state in: VESTA_DIR, the
// config's `dir`, or ~/.local/share/vesta.
func (c *Config) StateDir() string {
	dir, _ := c.StateDirSource()
	return dir
}

// StateDirSource is StateDir with what chose the directory.
func (c *Config) StateDirSource() (dir, source string) {
	if d := os.Getenv("VESTA_DIR"); d != "" {
		return d, "$VESTA_DIR"
	}
	if c.Dir != "" {
		return c.Dir, "`dir` in the config file"
	}
	return DefaultStateDir(), "default (no $VESTA_DIR, no `dir` in the config file)"
}

// Location returns the zone schedules and quiet hours are read in.
func (c *Config) Location() (*time.Location, error) {
	if c.Timezone == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("config timezone %q: %w", c.Timezone, err)
	}
	return loc, nil
}

// IsFakeMode reports whether the board is the JSON file in the state
// directory.
func (c *Config) IsFakeMode() bool { return c.APIMode == APIModeFake }

// Load reads config from file and environment, with proper precedence.
// Priority: env var > config file > defaults
func Load() (*Config, error) {
	cfg := &Config{
		Device:  DeviceNote,   // default
		APIMode: APIModeCloud, // default
	}

	// Try to load from config file
	file, _ := paths()
	if data, err := os.ReadFile(file); err == nil {
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("failed to parse config file: %w", err)
		}
	}

	cfg.APIModeFrom = "default"
	if cfg.APIMode != APIModeCloud {
		cfg.APIModeFrom = "config file"
	}
	if cfg.Token != "" {
		cfg.TokenFrom = "config file"
	}
	if cfg.LocalToken != "" {
		cfg.LocalTokenFrom = "config file"
	}
	if cfg.LocalURL != "" {
		cfg.LocalURLFrom = "config file"
	}

	// Environment variables override config file
	if envToken := os.Getenv("VESTABOARD_API_KEY"); envToken != "" {
		cfg.Token = envToken
		cfg.TokenFrom = "$VESTABOARD_API_KEY"
		os.Unsetenv("VESTABOARD_API_KEY")
	}
	if envLocalToken := os.Getenv("VESTABOARD_LOCAL_API_KEY"); envLocalToken != "" {
		cfg.LocalToken = envLocalToken
		cfg.LocalTokenFrom = "$VESTABOARD_LOCAL_API_KEY"
		os.Unsetenv("VESTABOARD_LOCAL_API_KEY")
	}
	if envLocalURL := os.Getenv("VESTABOARD_LOCAL_URL"); envLocalURL != "" {
		cfg.LocalURL = envLocalURL
		cfg.LocalURLFrom = "$VESTABOARD_LOCAL_URL"
	}
	if envAPIMode := os.Getenv("VESTABOARD_API_MODE"); envAPIMode != "" {
		cfg.APIMode = envAPIMode
		cfg.APIModeFrom = "$VESTABOARD_API_MODE"
	}

	if name := os.Getenv("VESTA_OWNER_NAME"); name != "" {
		cfg.OwnerName = name
	}

	// Default APIMode if empty
	if cfg.APIMode == "" {
		cfg.APIMode = APIModeCloud
	}
	// A mistyped mode must not fall through to the real board.
	if !ValidAPIMode(cfg.APIMode) {
		return nil, fmt.Errorf("invalid API mode %q. Use 'cloud', 'local' or 'fake'", cfg.APIMode)
	}

	return cfg, nil
}

// Save writes the config to the config file
func (c *Config) Save() error {
	// Ensure config directory exists
	configFile, configDir := paths()
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	if err := os.WriteFile(configFile, data, 0600); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}

// GetToken returns the token, with a helpful error if not configured
func (c *Config) GetToken() (string, error) {
	if c.Token == "" {
		return "", fmt.Errorf("no API token configured. Run 'vesta config set token <key>' or set VESTABOARD_API_KEY")
	}
	return c.Token, nil
}

// MaskedToken returns the token with all but the last 4 characters masked
func (c *Config) MaskedToken() string {
	if c.Token == "" {
		return "(not set)"
	}
	if len(c.Token) <= 4 {
		return "****"
	}
	return "****" + c.Token[len(c.Token)-4:]
}

// ValidDevice checks if the device type is valid
func ValidDevice(device string) bool {
	return device == DeviceNote || device == DeviceFlagship
}

// ValidAPIMode checks if the API mode is valid
func ValidAPIMode(mode string) bool {
	return mode == APIModeCloud || mode == APIModeLocal || mode == APIModeFake
}

// GetLocalToken returns the local API token, with a helpful error if not configured
func (c *Config) GetLocalToken() (string, error) {
	if c.LocalToken == "" {
		return "", fmt.Errorf("no local API token configured. Run 'vesta config set local-token' or set VESTABOARD_LOCAL_API_KEY")
	}
	return c.LocalToken, nil
}

// GetLocalURL returns the local API URL, with a helpful error if not configured
func (c *Config) GetLocalURL() (string, error) {
	if c.LocalURL == "" {
		return "", fmt.Errorf("no local URL configured. Run 'vesta config set local-url <ip:port>' or set VESTABOARD_LOCAL_URL")
	}
	return c.LocalURL, nil
}

// MaskedLocalToken returns the local token with all but the last 4 characters masked
func (c *Config) MaskedLocalToken() string {
	if c.LocalToken == "" {
		return "(not set)"
	}
	if len(c.LocalToken) <= 4 {
		return "****"
	}
	return "****" + c.LocalToken[len(c.LocalToken)-4:]
}

// IsLocalMode returns true if the API mode is set to local
func (c *Config) IsLocalMode() bool {
	return c.APIMode == APIModeLocal
}
