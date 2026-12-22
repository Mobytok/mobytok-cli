package auth

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Mobytok/mobytok-cli/internal/config"
)

type LoginOptions struct {
	BaseURL   string
	NoBrowser bool
	Device    string
	Timeout   time.Duration
}

type tokenResponse struct {
	APIKey     string         `json:"api_key"`
	KeyID      string         `json:"key_id"`
	MaskedKey  string         `json:"masked_key"`
	APIBase    string         `json:"api_base"`
	OpenAIBase string         `json:"openai_base"`
	Models     []config.Model `json:"models"`
	ExpiresAt  string         `json:"expires_at"`
	Error      string         `json:"error"`
	Code       string         `json:"code"`
}

type StatusResponse struct {
	User struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"user"`
	Key struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Masked string `json:"masked"`
	} `json:"key"`
	Membership struct {
		Active bool   `json:"active"`
		Until  string `json:"until"`
		Plan   struct {
			Name string `json:"name"`
		} `json:"plan"`
	} `json:"membership"`
	APIBase    string         `json:"api_base"`
	OpenAIBase string         `json:"openai_base"`
	Models     []config.Model `json:"models"`
	Error      string         `json:"error"`
}

func DeviceName() string {
	h, err := os.Hostname()
	if err != nil || strings.TrimSpace(h) == "" {
		return "device"
	}
	h = strings.TrimSpace(h)
	if len(h) > 40 {
		h = h[:40]
	}
	return h
}

func Login(ctx context.Context, opts LoginOptions) (*config.Credentials, error) {
	base := config.ResolveBaseURL(opts.BaseURL)
	device := opts.Device
	if device == "" {
		device = DeviceName()
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}

	pkce, err := GeneratePKCE()
	if err != nil {
		return nil, err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on loopback: %w", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	authURL, err := url.Parse(base + "/cli/auth")
	if err != nil {
		return nil, err
	}
	q := authURL.Query()
	q.Set("code_challenge", pkce.Challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("redirect_uri", redirectURI)
	q.Set("state", pkce.State)
	q.Set("device", device)
	authURL.RawQuery = q.Encode()

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != pkce.State {
			http.Error(w, "Invalid state", http.StatusBadRequest)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><html><body style=\"font-family:system-ui;padding:48px;text-align:center\"><h2>Connected to MobyTok</h2><p>You can close this tab and return to your terminal.</p></body></html>")
		select {
		case codeCh <- code:
		default:
		}
	})

	srv := &http.Server{Handler: mux}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case errCh <- err:
			default:
			}
		}
	}()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	opened := false
	if !opts.NoBrowser {
		if err := openBrowser(authURL.String()); err == nil {
			opened = true
		}
	}

	if opened {
		fmt.Fprintf(os.Stderr, "Opening browser to sign in to MobyTok...\nIf it didn't open, visit:\n  %s\n\nWaiting for approval...\n", authURL.String())
	} else {
		fmt.Fprintf(os.Stderr, "Open this URL in your browser to sign in to MobyTok:\n  %s\n\nAfter approving, if you are on a remote machine, paste the full callback URL (or code) below:\n", authURL.String())
		readCtx, stopRead := context.WithCancel(ctx)
		defer stopRead()
		go readManualCallback(readCtx, codeCh, pkce.State, os.Stdin, os.Stderr)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errors.New("login timed out waiting for browser approval")
	}

	creds, err := ExchangeCode(ctx, base, code, pkce.Verifier, device)
	if err != nil {
		return nil, err
	}
	if err := config.Save(creds); err != nil {
		return nil, fmt.Errorf("save credentials: %w", err)
	}
	return creds, nil
}

// ANSI escape sequences, including the bracketed-paste markers (ESC[200~ ... ESC[201~)
// that many terminals wrap around pasted text.
var ansiSequenceRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// Authorization codes are 32 random bytes in base64url (43 chars). Runs shorter
// than the minimum are treated as truncated pastes and rejected, so the caller
// can ask for a re-paste instead of sending garbage to the server.
const minCodeLen, maxCodeLen = 43, 200

var codeParamRE = regexp.MustCompile(`[?&]code=([A-Za-z0-9_-]+)`)
var stateParamRE = regexp.MustCompile(`[?&]state=([A-Za-z0-9_-]+)`)
var standaloneCodeRE = regexp.MustCompile(`[A-Za-z0-9_-]{43,200}`)

const maxPastedLines = 8

// sanitizePaste strips ANSI/bracketed-paste escape sequences from a line of input.
func sanitizePaste(line string) string {
	return strings.TrimSpace(ansiSequenceRE.ReplaceAllString(line, ""))
}

// extractAuthorizationCode pulls the PKCE code out of pasted text. It accepts a
// full callback URL (with or without a matching state) or a bare code token.
// Partial or truncated tokens are rejected so the caller can ask for a re-paste
// instead of sending garbage to the server.
func extractAuthorizationCode(text, expectedState string) (code string, stateMismatch bool) {
	if m := codeParamRE.FindStringSubmatch(text); m != nil && len(m[1]) >= minCodeLen && len(m[1]) <= maxCodeLen {
		code = m[1]
		if st := stateParamRE.FindStringSubmatch(text); st != nil && st[1] != expectedState {
			return "", true
		}
		return code, false
	}
	// An authorize URL (carries code_challenge) or a malformed code= parameter is
	// not a callback URL; never salvage a bare token from it. The PKCE challenge
	// is the same length as a real code and would otherwise be extracted by mistake.
	if strings.Contains(text, "code_challenge=") || strings.Contains(text, "code=") {
		return "", false
	}
	if m := standaloneCodeRE.FindString(text); m != "" {
		return m, false
	}
	return "", false
}

// readManualCallback reads pasted input until it yields a usable authorization
// code. It tolerates terminal escape sequences, line-wrapped URLs and repeated
// attempts, and reports what went wrong instead of failing silently.
func readManualCallback(ctx context.Context, codeCh chan<- string, expectedState string, stdin io.Reader, out io.Writer) {
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var recent []string
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if !scanner.Scan() {
			return
		}
		line := sanitizePaste(scanner.Text())
		if line == "" {
			continue
		}
		recent = append(recent, line)
		if len(recent) > maxPastedLines {
			recent = recent[len(recent)-maxPastedLines:]
		}
		// Try the newest line first, then the accumulation of recent lines so a
		// URL wrapped across pasted lines is stitched back together.
		mismatch := false
		for _, candidate := range []string{line, strings.Join(recent, "")} {
			code, stateMismatch := extractAuthorizationCode(candidate, expectedState)
			if stateMismatch {
				mismatch = true
				break
			}
			if code != "" {
				select {
				case codeCh <- code:
				default:
				}
				return
			}
		}
		if mismatch {
			fmt.Fprintln(out, "That callback URL belongs to a different login attempt. Paste the URL shown by the current 'mt login' run.")
			continue
		}
		fmt.Fprintln(out, "Could not read an authorization code from that input. Paste the full callback URL (or the code) from your browser.")
	}
}

func ExchangeCode(ctx context.Context, base, code, verifier, device string) (*config.Credentials, error) {
	payload := map[string]string{
		"code":                  code,
		"code_verifier":         verifier,
		"code_challenge_method": "S256",
		"device":                device,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/cli/token", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var tr tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return nil, fmt.Errorf("invalid server response (%d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		if tr.Error != "" {
			if tr.Code == "invalid_code" {
				return nil, fmt.Errorf("%w. Authorization codes are single-use and expire 5 minutes after approval; re-run 'mt login' to get a fresh one.", errors.New(tr.Error))
			}
			return nil, errors.New(tr.Error)
		}
		return nil, fmt.Errorf("token exchange failed (%d)", resp.StatusCode)
	}
	if tr.APIKey == "" {
		return nil, errors.New("server did not return an api_key")
	}
	c := &config.Credentials{
		APIKey:     tr.APIKey,
		KeyID:      tr.KeyID,
		MaskedKey:  tr.MaskedKey,
		BaseURL:    strings.TrimRight(base, "/"),
		APIBase:    tr.APIBase,
		OpenAIBase: tr.OpenAIBase,
		Models:     tr.Models,
		ExpiresAt:  tr.ExpiresAt,
	}
	c.Normalize()
	return c, nil
}

func Status(ctx context.Context, creds *config.Credentials) (*StatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, creds.BaseURL+"/api/cli/status", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+creds.APIKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var sr StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return nil, fmt.Errorf("invalid server response (%d)", resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		if sr.Error != "" {
			return nil, errors.New(sr.Error)
		}
		return nil, fmt.Errorf("status failed (%d)", resp.StatusCode)
	}
	return &sr, nil
}

func Logout(ctx context.Context, creds *config.Credentials) error {
	if creds != nil && creds.APIKey != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, creds.BaseURL+"/api/cli/logout", nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+creds.APIKey)
			client := &http.Client{Timeout: 10 * time.Second}
			resp, err := client.Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
		}
	}
	return config.Clear()
}

func openBrowser(rawURL string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", rawURL).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	default:
		return exec.Command("xdg-open", rawURL).Start()
	}
}
