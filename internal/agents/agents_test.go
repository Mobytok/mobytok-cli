package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mobytok/mobytok-cli/internal/config"
)

func envMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

func testCreds() *config.Credentials {
	c := &config.Credentials{
		APIKey:     "sk-secret-value",
		BaseURL:    "https://mobytok.vn",
		APIBase:    "https://mobytok.vn",
		OpenAIBase: "https://mobytok.vn/v1",
		Models:     config.DefaultModels(),
	}
	return c
}

func TestResolveModel(t *testing.T) {
	models := config.DefaultModels()
	if got := ResolveModel("", models); got != "code-core" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveModel("boost", models); got != "code-boost" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveModel("lite", models); got != "code-lite" {
		t.Fatalf("got %q", got)
	}
	if got := ResolveModel("custom-alias", models); got != "custom-alias" {
		t.Fatalf("got %q", got)
	}
}

func TestPrepareClaude(t *testing.T) {
	p, err := prepareClaude(testCreds(), "boost", []string{"-p", "hi"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Cleanup()
	env := envMap(p.Env)
	if env["ANTHROPIC_BASE_URL"] != "https://mobytok.vn" {
		t.Fatalf("bad base url: %q", env["ANTHROPIC_BASE_URL"])
	}
	if env["ANTHROPIC_AUTH_TOKEN"] != "sk-secret-value" {
		t.Fatalf("bad auth token")
	}
	if env["ANTHROPIC_API_KEY"] != "" {
		t.Fatalf("ANTHROPIC_API_KEY must be cleared, got %q", env["ANTHROPIC_API_KEY"])
	}
	if env["ANTHROPIC_MODEL"] != "code-boost" {
		t.Fatalf("bad model: %q", env["ANTHROPIC_MODEL"])
	}
}

func TestPrepareCodexEphemeralCleanup(t *testing.T) {
	p, err := prepareCodex(testCreds(), "core", nil)
	if err != nil {
		t.Fatal(err)
	}
	env := envMap(p.Env)
	codexHome := env["CODEX_HOME"]
	if codexHome == "" {
		t.Fatalf("missing CODEX_HOME")
	}
	raw, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	if !strings.Contains(string(raw), `base_url = "https://mobytok.vn/v1"`) || !strings.Contains(string(raw), `wire_api = "responses"`) {
		t.Fatalf("unexpected config.toml: %s", string(raw))
	}
	p.Cleanup()
	if _, err := os.Stat(codexHome); !os.IsNotExist(err) {
		t.Fatalf("expected temp CODEX_HOME to be removed")
	}
}

func TestPrepareOpenCodeEphemeralCleanup(t *testing.T) {
	p, err := prepareOpenCode(testCreds(), "lite", nil)
	if err != nil {
		t.Fatal(err)
	}
	env := envMap(p.Env)
	cfg := env["OPENCODE_CONFIG"]
	if cfg == "" {
		t.Fatalf("missing OPENCODE_CONFIG")
	}
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read opencode.json: %v", err)
	}
	if !strings.Contains(string(raw), `"mobytok/code-lite"`) || strings.Contains(string(raw), "sk-secret-value") {
		t.Fatalf("unexpected opencode.json: %s", string(raw))
	}
	p.Cleanup()
	if _, err := os.Stat(filepath.Dir(cfg)); !os.IsNotExist(err) {
		t.Fatalf("expected temp opencode dir to be removed")
	}
}

func TestPreparePiEphemeralCleanup(t *testing.T) {
	p, err := preparePi(testCreds(), "boost", nil)
	if err != nil {
		t.Fatal(err)
	}
	env := envMap(p.Env)
	agentDir := env["PI_CODING_AGENT_DIR"]
	if agentDir == "" {
		t.Fatalf("missing PI_CODING_AGENT_DIR")
	}
	raw, err := os.ReadFile(filepath.Join(agentDir, "models.json"))
	if err != nil {
		t.Fatalf("read models.json: %v", err)
	}
	if !strings.Contains(string(raw), `"apiKey": "$MOBYTOK_API_KEY"`) || strings.Contains(string(raw), "sk-secret-value") {
		t.Fatalf("unexpected models.json: %s", string(raw))
	}
	if strings.Join(p.Args, " ") != "--provider mobytok --model code-boost" {
		t.Fatalf("unexpected args: %v", p.Args)
	}
	p.Cleanup()
	if _, err := os.Stat(agentDir); !os.IsNotExist(err) {
		t.Fatalf("expected temp pi dir to be removed")
	}
}
