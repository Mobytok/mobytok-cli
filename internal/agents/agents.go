package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/Mobytok/mobytok-cli/internal/config"
)

type Prepared struct {
	Binary  string
	Args    []string
	Env     []string
	Cleanup func()
}

type Spec struct {
	Name        string
	Binary      string
	InstallHint string
	Prepare     func(creds *config.Credentials, model string, args []string) (*Prepared, error)
}

var Registry = map[string]Spec{
	"claude": {
		Name:        "claude",
		Binary:      "claude",
		InstallHint: "npm install -g @anthropic-ai/claude-code",
		Prepare:     prepareClaude,
	},
	"codex": {
		Name:        "codex",
		Binary:      "codex",
		InstallHint: "npm install -g @openai/codex",
		Prepare:     prepareCodex,
	},
	"opencode": {
		Name:        "opencode",
		Binary:      "opencode",
		InstallHint: "curl -fsSL https://opencode.ai/install | bash",
		Prepare:     prepareOpenCode,
	},
	"pi": {
		Name:        "pi",
		Binary:      "pi",
		InstallHint: "npm install -g @mariozechner/pi-coding-agent",
		Prepare:     preparePi,
	},
}

func Names() []string {
	return []string{"claude", "codex", "opencode", "pi"}
}

// ResolveModel expands short aliases (lite, core, boost) to full MobyTok model IDs.
func ResolveModel(input string, models []config.Model) string {
	v := strings.TrimSpace(input)
	if v == "" {
		if hasModel(models, "code-core") {
			return "code-core"
		}
		if len(models) > 0 {
			return models[0].Alias
		}
		return "code-core"
	}
	switch strings.ToLower(v) {
	case "lite":
		return "code-lite"
	case "core":
		return "code-core"
	case "boost":
		return "code-boost"
	default:
		return v
	}
}

func hasModel(models []config.Model, alias string) bool {
	for _, m := range models {
		if m.Alias == alias {
			return true
		}
	}
	return false
}

func contextWindowFor(models []config.Model, alias string) int {
	for _, m := range models {
		if m.Alias == alias && m.ContextWindow > 0 {
			return m.ContextWindow
		}
	}
	return 200000
}

// setEnv returns a copy of base env with overrides applied (replacing existing keys).
func setEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		if v, exists := overrides[k]; exists {
			out = append(out, k+"="+v)
			seen[k] = true
		} else {
			out = append(out, kv)
		}
	}
	for k, v := range overrides {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func noop() {}

func prepareClaude(creds *config.Credentials, model string, args []string) (*Prepared, error) {
	m := ResolveModel(model, creds.Models)
	ctxTokens := strconv.Itoa(contextWindowFor(creds.Models, m))
	env := setEnv(os.Environ(), map[string]string{
		"ANTHROPIC_BASE_URL":             creds.APIBase,
		"ANTHROPIC_AUTH_TOKEN":           creds.APIKey,
		"ANTHROPIC_API_KEY":              "",
		"ANTHROPIC_MODEL":                m,
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   "code-boost",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "code-core",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  "code-lite",
		"CLAUDE_CODE_MAX_CONTEXT_TOKENS": ctxTokens,
	})
	return &Prepared{
		Binary:  "claude",
		Args:    args,
		Env:     env,
		Cleanup: noop,
	}, nil
}

func prepareCodex(creds *config.Credentials, model string, args []string) (*Prepared, error) {
	m := ResolveModel(model, creds.Models)
	tmpDir, err := os.MkdirTemp("", "mt-codex-*")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	toml := fmt.Sprintf(`model = %q
model_provider = "mobytok"

[model_providers.mobytok]
name = "MobyTok"
base_url = %q
env_key = "MOBYTOK_API_KEY"
wire_api = "responses"
`, m, creds.OpenAIBase)
	cfgPath := filepath.Join(tmpDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(toml), 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	env := setEnv(os.Environ(), map[string]string{
		"CODEX_HOME":      tmpDir,
		"MOBYTOK_API_KEY": creds.APIKey,
	})
	return &Prepared{
		Binary:  "codex",
		Args:    args,
		Env:     env,
		Cleanup: func() { _ = os.RemoveAll(tmpDir) },
	}, nil
}

func prepareOpenCode(creds *config.Credentials, model string, args []string) (*Prepared, error) {
	m := ResolveModel(model, creds.Models)
	tmpDir, err := os.MkdirTemp("", "mt-opencode-*")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	modelsMap := make(map[string]map[string]any, len(creds.Models))
	for _, mod := range creds.Models {
		name := mod.DisplayName
		if name == "" {
			name = mod.Alias
		}
		modelsMap[mod.Alias] = map[string]any{"name": name}
	}
	payload := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"provider": map[string]any{
			"mobytok": map[string]any{
				"npm":  "@ai-sdk/openai-compatible",
				"name": "MobyTok",
				"options": map[string]any{
					"baseURL": creds.OpenAIBase,
					"apiKey":  "{env:MOBYTOK_API_KEY}",
				},
				"models": modelsMap,
			},
		},
		"model": "mobytok/" + m,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	cfgPath := filepath.Join(tmpDir, "opencode.json")
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	env := setEnv(os.Environ(), map[string]string{
		"OPENCODE_CONFIG": cfgPath,
		"MOBYTOK_API_KEY": creds.APIKey,
	})
	return &Prepared{
		Binary:  "opencode",
		Args:    args,
		Env:     env,
		Cleanup: func() { _ = os.RemoveAll(tmpDir) },
	}, nil
}

func preparePi(creds *config.Credentials, model string, args []string) (*Prepared, error) {
	m := ResolveModel(model, creds.Models)
	tmpDir, err := os.MkdirTemp("", "mt-pi-*")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	piModels := make([]map[string]any, 0, len(creds.Models))
	for _, mod := range creds.Models {
		name := mod.DisplayName
		if name == "" {
			name = mod.Alias
		}
		ctxWin := mod.ContextWindow
		if ctxWin <= 0 {
			ctxWin = 200000
		}
		maxTok := mod.MaxOutputTokens
		if maxTok <= 0 {
			maxTok = 32000
		}
		piModels = append(piModels, map[string]any{
			"id":            mod.Alias,
			"name":          name,
			"contextWindow": ctxWin,
			"maxTokens":     maxTok,
			"reasoning":     mod.Alias == "code-boost",
			"input":         []string{"text", "image"},
		})
	}
	payload := map[string]any{
		"providers": map[string]any{
			"mobytok": map[string]any{
				"name":    "MobyTok",
				"baseUrl": creds.OpenAIBase,
				"api":     "openai-completions",
				"apiKey":  "$MOBYTOK_API_KEY",
				"models":  piModels,
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	cfgPath := filepath.Join(tmpDir, "models.json")
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	finalArgs := make([]string, 0, len(args)+4)
	if !hasFlag(args, "--provider") {
		finalArgs = append(finalArgs, "--provider", "mobytok")
	}
	if !hasFlag(args, "--model") {
		finalArgs = append(finalArgs, "--model", m)
	}
	finalArgs = append(finalArgs, args...)
	env := setEnv(os.Environ(), map[string]string{
		"PI_CODING_AGENT_DIR": tmpDir,
		"MOBYTOK_API_KEY":     creds.APIKey,
	})
	return &Prepared{
		Binary:  "pi",
		Args:    finalArgs,
		Env:     env,
		Cleanup: func() { _ = os.RemoveAll(tmpDir) },
	}, nil
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

// Run spawns the prepared agent with inherited stdio and returns its exit code.
func Run(ctx context.Context, spec Spec, creds *config.Credentials, model string, args []string) (int, error) {
	if _, err := exec.LookPath(spec.Binary); err != nil {
		return 127, fmt.Errorf("%s not found on PATH. Install with:\n  %s", spec.Binary, spec.InstallHint)
	}
	prep, err := spec.Prepare(creds, model, args)
	if err != nil {
		return 1, err
	}
	defer prep.Cleanup()

	cmd := exec.CommandContext(ctx, prep.Binary, prep.Args...)
	cmd.Env = prep.Env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return 1, err
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()

	err = cmd.Wait()
	close(done)
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, err
}
