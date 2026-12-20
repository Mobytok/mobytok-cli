package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const DefaultBaseURL = "https://mobytok.vn"

type Model struct {
	Alias           string `json:"alias"`
	DisplayName     string `json:"display_name"`
	ContextWindow   int    `json:"context_window"`
	MaxOutputTokens int    `json:"max_output_tokens"`
}

type Credentials struct {
	APIKey     string  `json:"api_key"`
	KeyID      string  `json:"key_id,omitempty"`
	MaskedKey  string  `json:"masked_key,omitempty"`
	BaseURL    string  `json:"base_url,omitempty"`
	APIBase    string  `json:"api_base"`
	OpenAIBase string  `json:"openai_base"`
	Models     []Model `json:"models,omitempty"`
	ExpiresAt  string  `json:"expires_at,omitempty"`
}

func DefaultModels() []Model {
	return []Model{
		{Alias: "code-lite", DisplayName: "Code Lite", ContextWindow: 200000, MaxOutputTokens: 32000},
		{Alias: "code-core", DisplayName: "Code Core", ContextWindow: 200000, MaxOutputTokens: 32000},
		{Alias: "code-boost", DisplayName: "Code Boost", ContextWindow: 200000, MaxOutputTokens: 32000},
	}
}

func ResolveBaseURL(override string) string {
	for _, candidate := range []string{override, os.Getenv("MOBYTOK_BASE_URL"), DefaultBaseURL} {
		v := strings.TrimRight(strings.TrimSpace(candidate), "/")
		if v != "" {
			return v
		}
	}
	return DefaultBaseURL
}

func Dir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "mobytok"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "mobytok"), nil
}

func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

func Load() (*Credentials, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var c Credentials
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.APIKey == "" {
		return nil, errors.New("empty api_key in credentials file")
	}
	c.Normalize()
	return &c, nil
}

func (c *Credentials) Normalize() {
	if c.BaseURL == "" {
		c.BaseURL = ResolveBaseURL("")
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.APIBase == "" {
		c.APIBase = c.BaseURL
	}
	c.APIBase = strings.TrimRight(c.APIBase, "/")
	if c.OpenAIBase == "" {
		c.OpenAIBase = c.APIBase + "/v1"
	}
	c.OpenAIBase = strings.TrimRight(c.OpenAIBase, "/")
	if len(c.Models) == 0 {
		c.Models = DefaultModels()
	}
}

func Save(c *Credentials) error {
	c.Normalize()
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := filepath.Join(dir, ".credentials.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "credentials.json"))
}

func Clear() error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// FromEnv builds ephemeral credentials when MOBYTOK_API_KEY is supplied.
func FromEnv() *Credentials {
	key := strings.TrimSpace(os.Getenv("MOBYTOK_API_KEY"))
	if key == "" {
		return nil
	}
	base := ResolveBaseURL("")
	c := &Credentials{
		APIKey:     key,
		BaseURL:    base,
		APIBase:    base,
		OpenAIBase: base + "/v1",
		Models:     DefaultModels(),
	}
	return c
}
