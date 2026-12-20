package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Mobytok/mobytok-cli/internal/agents"
	"github.com/Mobytok/mobytok-cli/internal/auth"
	"github.com/Mobytok/mobytok-cli/internal/config"
	"github.com/Mobytok/mobytok-cli/internal/update"
)

var version = "dev"

func main() {
	ctx := context.Background()
	args := os.Args[1:]
	if len(args) == 0 {
		printHelp()
		return
	}

	switch args[0] {
	case "help", "-h", "--help":
		printHelp()
	case "version", "-v", "--version":
		fmt.Printf("mt %s\n", version)
	case "login":
		runLogin(ctx, args[1:])
	case "logout":
		runLogout(ctx)
	case "status":
		runStatus(ctx)
	case "update":
		if err := update.SelfUpdate(ctx, version); err != nil {
			fatalf("update failed: %v", err)
		}
	default:
		spec, ok := agents.Registry[args[0]]
		if !ok {
			fatalf("unknown command %q\n\nRun 'mt help' for usage.", args[0])
		}
		runAgent(ctx, spec, args[1:])
	}
}

func runLogin(ctx context.Context, args []string) {
	var opts auth.LoginOptions
	var directToken string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--no-browser":
			opts.NoBrowser = true
		case "--base-url":
			if i+1 < len(args) {
				i++
				opts.BaseURL = args[i]
			}
		case "--token":
			if i+1 < len(args) {
				i++
				directToken = args[i]
			}
		case "--device":
			if i+1 < len(args) {
				i++
				opts.Device = args[i]
			}
		}
	}
	if directToken != "" {
		base := config.ResolveBaseURL(opts.BaseURL)
		c := &config.Credentials{
			APIKey:     strings.TrimSpace(directToken),
			BaseURL:    base,
			APIBase:    base,
			OpenAIBase: base + "/v1",
			Models:     config.DefaultModels(),
		}
		if err := config.Save(c); err != nil {
			fatalf("save credentials: %v", err)
		}
		fmt.Println("Saved MobyTok API key.")
		return
	}
	creds, err := auth.Login(ctx, opts)
	if err != nil {
		fatalf("login failed: %v", err)
	}
	fmt.Printf("Connected to MobyTok (%s).\n", creds.MaskedKey)
}

func runLogout(ctx context.Context) {
	creds, _ := config.Load()
	if err := auth.Logout(ctx, creds); err != nil {
		fatalf("logout failed: %v", err)
	}
	fmt.Println("Signed out of MobyTok and cleared local credentials.")
}

func runStatus(ctx context.Context) {
	creds := config.FromEnv()
	if creds == nil {
		var err error
		creds, err = config.Load()
		if err != nil {
			fatalf("not logged in. Run 'mt login' or 'mt claude'.")
		}
	}
	st, err := auth.Status(ctx, creds)
	if err != nil {
		fatalf("status check failed: %v", err)
	}
	fmt.Printf("Account: %s\n", st.User.Email)
	fmt.Printf("Key:     %s (%s)\n", st.Key.Name, st.Key.Masked)
	if st.Membership.Active {
		fmt.Printf("Plan:    %s (active until %s)\n", st.Membership.Plan.Name, st.Membership.Until)
	} else {
		fmt.Printf("Plan:    inactive (renew at %s/billing)\n", creds.BaseURL)
	}
	if len(st.Models) > 0 {
		aliases := make([]string, 0, len(st.Models))
		for _, m := range st.Models {
			aliases = append(aliases, m.Alias)
		}
		fmt.Printf("Models:  %s\n", strings.Join(aliases, ", "))
	}
}

func runAgent(ctx context.Context, spec agents.Spec, args []string) {
	var model string
	pass := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if (args[i] == "-m" || args[i] == "--model") && i+1 < len(args) {
			model = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--model=") {
			model = strings.TrimPrefix(args[i], "--model=")
			continue
		}
		pass = append(pass, args[i])
	}

	creds := config.FromEnv()
	if creds == nil {
		var err error
		creds, err = config.Load()
		if err != nil {
			creds, err = auth.Login(ctx, auth.LoginOptions{})
			if err != nil {
				fatalf("login failed: %v", err)
			}
		}
	}

	code, err := agents.Run(ctx, spec, creds, model, pass)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mt: %v\n", err)
	}
	os.Exit(code)
}

func printHelp() {
	fmt.Printf(`mt %s — Run coding agents on MobyTok without touching your configs

Usage:
  mt <agent> [-m lite|core|boost|<alias>] [agent args...]
  mt login [--no-browser] [--token <key>] [--base-url <url>]
  mt status
  mt logout
  mt update
  mt version

Agents:
  claude    Claude Code (Anthropic Messages API)
  codex     Codex CLI (OpenAI Responses API)
  opencode  OpenCode (OpenAI-compatible)
  pi        Pi coding agent (OpenAI-compatible)

Environment:
  MOBYTOK_API_KEY   Use an API key directly without storing credentials
  MOBYTOK_BASE_URL  Override MobyTok base URL (default: %s)
`, version, config.DefaultBaseURL)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "mt: "+format+"\n", args...)
	os.Exit(1)
}
