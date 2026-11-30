// Package config persists TUI-only preferences (favorites, sort order).
// VPN settings live in the daemon, never here.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	// Favorites holds location ids ("us-ca") and hostnames ("us-ca1.wg.ivpn.net").
	Favorites []string `json:"favorites"`
	SortMode  int      `json:"sort_mode"`
	LastTab   int      `json:"last_tab"`
	// HideSensitive masks IPs, locations and server names on screen.
	HideSensitive bool `json:"hide_sensitive"`
	// NoAutoPing skips pinging every server at startup.
	NoAutoPing bool `json:"no_auto_ping"`
	// EAALockMinutes forgets the EAA password after this much inactivity:
	// 0 = default (10), -1 = never.
	EAALockMinutes int `json:"eaa_lock_minutes"`

	// Appearance.
	// Theme is a built-in theme id ("default", "high-contrast", ...).
	Theme string `json:"theme,omitempty"`
	// Colors overrides single theme colors by role ("muted": "#D0D0D0" or "250").
	Colors map[string]string `json:"colors,omitempty"`
	// BoldText draws all text in bold.
	BoldText bool `json:"bold_text,omitempty"`
	// FontSize (points) for terminal windows ivpn-tui opens itself; 0 = the terminal's default.
	FontSize int `json:"font_size,omitempty"`
	// DashboardWidth of the dashboard card in columns: 0 = fit the content, -1 = full width.
	DashboardWidth int `json:"dashboard_width,omitempty"`

	path string
}

func defaultPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "ivpn-tui", "config.json")
}

// Load never fails: a missing or corrupt file yields defaults.
func Load() *Config {
	c := &Config{path: defaultPath()}
	if b, err := os.ReadFile(c.path); err == nil {
		_ = json.Unmarshal(b, c)
	}
	return c
}

// Save writes the config. A Config not made by Load (tests) is not saved.
func (c *Config) Save() error {
	if c.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// EAALockAfter returns the inactivity lock in minutes, or -1 for never.
func (c *Config) EAALockAfter() int {
	if c.EAALockMinutes == 0 {
		return 10
	}
	return c.EAALockMinutes
}

func (c *Config) IsFavorite(id string) bool {
	for _, f := range c.Favorites {
		if f == id {
			return true
		}
	}
	return false
}

// ToggleFavorite flips id and reports the new state.
func (c *Config) ToggleFavorite(id string) bool {
	for i, f := range c.Favorites {
		if f == id {
			c.Favorites = append(c.Favorites[:i], c.Favorites[i+1:]...)
			return false
		}
	}
	c.Favorites = append(c.Favorites, id)
	return true
}
