// Package config reads, writes, and resolves user config files for the mmx
// CLI. Mirrors mmx-cli/src/config/{paths,schema,loader}.ts.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/btwiuse/mmx/mmx/internal/errs"
)

// ── Region / hosts ─────────────────────────────────────────────────────────

// Region is "global" or "cn".
type Region string

const (
	RegionGlobal Region = "global"
	RegionCN     Region = "cn"
)

// AllRegions lists every supported region in deterministic order.
var AllRegions = []Region{RegionGlobal, RegionCN}

// IsValidRegion reports whether r is a known region.
func IsValidRegion(r Region) bool {
	for _, v := range AllRegions {
		if v == r {
			return true
		}
	}
	return false
}

// Hosts is the per-region host mapping.
type Hosts struct {
	API   string
	OAuth string
	Docs  string
}

// RegionHosts returns the host triples for the given region.
func RegionHosts(r Region) Hosts {
	switch r {
	case RegionCN:
		return Hosts{
			API:   "https://api.minimaxi.com",
			OAuth: "https://account.minimaxi.com",
			Docs:  "https://platform.minimaxi.com",
		}
	default:
		return Hosts{
			API:   "https://api.minimax.io",
			OAuth: "https://account.minimax.io",
			Docs:  "https://platform.minimax.io",
		}
	}
}

// ── File format ─────────────────────────────────────────────────────────────

// OAuthCredentials is the persisted OAuth (device-flow) state.
type OAuthCredentials struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    string `json:"expires_at"` // RFC 3339
	Region       Region `json:"region,omitempty"`
	ResourceURL  string `json:"resource_url,omitempty"`
	Account      string `json:"account,omitempty"`
	TokenType    string `json:"token_type,omitempty"`
}

// File is the on-disk JSON shape of config.json.
type File struct {
	APIKey             string            `json:"api_key,omitempty"`
	Region             Region            `json:"region,omitempty"`
	BaseURL            string            `json:"base_url,omitempty"`
	Output             string            `json:"output,omitempty"`
	Timeout            int               `json:"timeout,omitempty"`
	Proxy              string            `json:"proxy,omitempty"`
	OAuth              *OAuthCredentials `json:"oauth,omitempty"`
	DefaultTextModel   string            `json:"default_text_model,omitempty"`
	DefaultSpeechModel string            `json:"default_speech_model,omitempty"`
	DefaultVideoModel  string            `json:"default_video_model,omitempty"`
}

// IsSecretKey reports whether the key looks like a secret-style API key
// (those use the separate quota/balance endpoint).
func IsSecretKey(apiKey string) bool {
	return strings.HasPrefix(apiKey, "sk-api-")
}

// ── Paths ──────────────────────────────────────────────────────────────────

// ConfigDir returns the absolute path to the user's mmx config directory.
// Honors MMX_CONFIG_DIR for testing / isolation.
func ConfigDir() string {
	if v := os.Getenv("MMX_CONFIG_DIR"); v != "" {
		return v
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".mmx")
	}
	return filepath.Join(os.TempDir(), ".mmx")
}

// ConfigPath returns the absolute path to the user's config.json.
func ConfigPath() string { return filepath.Join(ConfigDir(), "config.json") }

// EnsureConfigDir creates the config directory (mode 0700) if missing.
func EnsureConfigDir() error {
	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	return nil
}

// ── Read / write ───────────────────────────────────────────────────────────

// LoadFile returns the parsed config.json (zero File when missing).
func LoadFile() File { return readFile() }

// readFile loads config.json. Returns a zero File when missing or
// corrupted (after emitting a stderr warning, matching upstream behavior).
func readFile() File {
	path := ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return File{}
		}
		return File{}
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: config file is corrupted. Run 'mmx config set' to reset.\n")
		return File{}
	}
	return parseRawConfig(raw)
}

// WriteFile serializes cfg to disk via a temp-file + rename with EXDEV
// fallback (copy + unlink). Mirrors js/src/config/loader.ts::writeConfigFile.
func WriteFile(cfg File) error {
	if err := EnsureConfigDir(); err != nil {
		return err
	}
	raw, err := cfgToMap(cfg)
	if err != nil {
		return err
	}
	path := ConfigPath()
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := renameCrossDevice(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// renameCrossDevice renames old → new, falling back to copy+unlink when
// the rename crosses filesystems (EXDEV).
func renameCrossDevice(oldPath, newPath string) error {
	if err := os.Rename(oldPath, newPath); err == nil {
		return nil
	} else if !isCrossDeviceErr(err) {
		return err
	}
	data, err := os.ReadFile(oldPath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(newPath, data, 0o600); err != nil {
		return err
	}
	return os.Remove(oldPath)
}

func isCrossDeviceErr(err error) bool {
	return errors.Is(err, fs.ErrInvalid) ||
		strings.Contains(err.Error(), "cross-device") ||
		strings.Contains(err.Error(), "EXDEV")
}

func parseRawConfig(raw map[string]any) File {
	var cfg File
	if v, ok := raw["api_key"].(string); ok {
		cfg.APIKey = v
	}
	if v, ok := raw["region"].(string); ok && IsValidRegion(Region(v)) {
		cfg.Region = Region(v)
	}
	if v, ok := raw["base_url"].(string); ok && strings.HasPrefix(v, "http") {
		cfg.BaseURL = v
	}
	if v, ok := raw["output"].(string); ok && (v == "text" || v == "json") {
		cfg.Output = v
	}
	if v, ok := raw["timeout"].(float64); ok && v > 0 {
		cfg.Timeout = int(v)
	}
	if v, ok := raw["proxy"].(string); ok && strings.HasPrefix(v, "http") {
		cfg.Proxy = v
	}
	if v, ok := raw["default_text_model"].(string); ok {
		cfg.DefaultTextModel = v
	}
	if v, ok := raw["default_speech_model"].(string); ok {
		cfg.DefaultSpeechModel = v
	}
	if v, ok := raw["default_video_model"].(string); ok {
		cfg.DefaultVideoModel = v
	}
	if o, ok := raw["oauth"].(map[string]any); ok {
		cfg.OAuth = parseOAuth(o)
	}
	return cfg
}

func parseOAuth(raw map[string]any) *OAuthCredentials {
	if raw == nil {
		return nil
	}
	at, _ := raw["access_token"].(string)
	if at == "" {
		return nil
	}
	rt, _ := raw["refresh_token"].(string)
	exp, _ := raw["expires_at"].(string)
	out := &OAuthCredentials{
		AccessToken:  at,
		RefreshToken: rt,
		ExpiresAt:    exp,
	}
	if v, ok := raw["region"].(string); ok && IsValidRegion(Region(v)) {
		out.Region = Region(v)
	}
	if v, ok := raw["resource_url"].(string); ok && strings.HasPrefix(v, "http") {
		out.ResourceURL = v
	}
	if v, ok := raw["account"].(string); ok && v != "" {
		out.Account = v
	}
	if v, ok := raw["token_type"].(string); ok {
		out.TokenType = v
	}
	return out
}

func cfgToMap(cfg File) (map[string]any, error) {
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// ── Helpers ────────────────────────────────────────────────────────────────

// RandomHex returns n random bytes hex-encoded. Used for OAuth state tokens.
func RandomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure is exceptional; fall back to a derived string.
		return fmt.Sprintf("fallback-%d", os.Getpid())
	}
	return hex.EncodeToString(buf)
}

// MaskToken shortens a token for display: "abcd…wxyz".
func MaskToken(token string) string {
	if token == "" {
		return "<empty>"
	}
	if len(token) < 12 {
		return "<invalid>"
	}
	return token[:4] + "…" + token[len(token)-4:]
}

// ValidateRegion throws a *errs.CLIError when r is not a known region.
func ValidateRegion(r Region) error {
	if !IsValidRegion(r) {
		return errs.New(errs.Usage,
			fmt.Sprintf("invalid region %q (use one of: %s)",
				r, strings.Join([]string{"global", "cn"}, ", ")))
	}
	return nil
}
