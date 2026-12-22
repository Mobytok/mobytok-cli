package auth

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

const (
	testState    = "qKzb8QR-vWFg7PrhDsLLbQ"
	testCode     = "8WXXRVupEPz-zUTGD9NETwZbdCJKkQoULBQf9uJmM8Q" // 43-char base64url
	testCallback = "http://127.0.0.1:43083/callback?code=" + testCode + "&state=" + testState
)

func TestSanitizePaste(t *testing.T) {
	cases := map[string]string{
		// bracketed-paste markers around a URL
		"\x1b[200~" + testCallback + "\x1b[201~": testCallback,
		// stray ANSI CSI sequence
		"\x1b[?2004h " + testCallback: testCallback,
		// surrounding whitespace
		"  " + testCallback + "  ": testCallback,
		// CRLF leftovers are handled by the scanner; bare CR inside is stripped as whitespace
		testCallback + "\r": testCallback,
	}
	for in, want := range cases {
		if got := sanitizePaste(in); got != want {
			t.Errorf("sanitizePaste(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExtractAuthorizationCode(t *testing.T) {
	wrapped := testCallback[:len("http://127.0.0.1:43083/callback?code=")+20] + "\n" +
		testCallback[len("http://127.0.0.1:43083/callback?code=")+20:]

	cases := []struct {
		name     string
		input    string
		wantCode string
		wantMis  bool
	}{
		{"full callback URL", testCallback, testCode, false},
		{"callback URL without state", "http://127.0.0.1:1/callback?code=" + testCode, testCode, false},
		{"bare code", testCode, testCode, false},
		{"bare code with surrounding text", "here you go: " + testCode, testCode, false},
		{"bracketed URL", "\x1b[200~" + testCallback + "\x1b[201~", testCode, false},
		{"wrapped URL stitched", strings.ReplaceAll(wrapped, "\n", ""), testCode, false},
		{"truncated code rejected", "http://127.0.0.1:1/callback?code=" + testCode[:20], "", false},
		{"short token rejected", "abcdef", "", false},
		{"auth URL without code rejected", "http://127.0.0.1:3999/cli/auth?code_challenge=Zch4ng3fAll43charsButNotACodeXXXXXXXXXXXXXX&redirect_uri=http%3A%2F%2F127.0.0.1%3A1%2Fcallback&state=" + testState, "", false},
		{"malformed code param rejected", "http://127.0.0.1:1/callback?code=", "", false},
		{"stale state flagged", "http://127.0.0.1:1/callback?code=" + testCode + "&state=OLDSTATE123", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, mismatch := extractAuthorizationCode(sanitizePaste(tc.input), testState)
			if code != tc.wantCode || mismatch != tc.wantMis {
				t.Errorf("extractAuthorizationCode(%q) = (%q, %v), want (%q, %v)", tc.input, code, mismatch, tc.wantCode, tc.wantMis)
			}
		})
	}
}

func readWithTimeout(t *testing.T, codeCh chan<- string, expectedState string, stdin string, out *bytes.Buffer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	readManualCallback(ctx, codeCh, expectedState, strings.NewReader(stdin), out)
}

func TestReadManualCallbackAcceptsCleanPaste(t *testing.T) {
	codeCh := make(chan string, 1)
	var out bytes.Buffer
	readWithTimeout(t, codeCh, testState, testCallback+"\n", &out)
	select {
	case got := <-codeCh:
		if got != testCode {
			t.Fatalf("got code %q, want %q", got, testCode)
		}
	default:
		t.Fatal("no code delivered")
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestReadManualCallbackRecoversFromGarbage(t *testing.T) {
	codeCh := make(chan string, 1)
	var out bytes.Buffer
	stdin := "some random text\n" + "\x1b[200~" + testCallback + "\x1b[201~\n"
	readWithTimeout(t, codeCh, testState, stdin, &out)
	select {
	case got := <-codeCh:
		if got != testCode {
			t.Fatalf("got code %q, want %q", got, testCode)
		}
	default:
		t.Fatal("no code delivered after garbage line")
	}
	if !strings.Contains(out.String(), "Could not read") {
		t.Fatalf("expected retry hint for garbage line, got: %s", out.String())
	}
}

func TestReadManualCallbackStitchesWrappedURL(t *testing.T) {
	codeCh := make(chan string, 1)
	var out bytes.Buffer
	half := len("http://127.0.0.1:43083/callback?code=") + 20
	wrapped := testCallback[:half] + "\n" + testCallback[half:] + "\n"
	readWithTimeout(t, codeCh, testState, wrapped, &out)
	select {
	case got := <-codeCh:
		if got != testCode {
			t.Fatalf("got code %q, want %q", got, testCode)
		}
	default:
		t.Fatal("no code delivered for wrapped URL")
	}
}

func TestReadManualCallbackRejectsStaleState(t *testing.T) {
	codeCh := make(chan string, 1)
	var out bytes.Buffer
	stale := "http://127.0.0.1:1/callback?code=" + testCode + "&state=OLDSTATE123\n"
	fresh := testCallback + "\n"
	readWithTimeout(t, codeCh, testState, stale+fresh, &out)
	select {
	case got := <-codeCh:
		if got != testCode {
			t.Fatalf("got code %q, want %q", got, testCode)
		}
	default:
		t.Fatal("no code delivered after stale-state paste")
	}
	if !strings.Contains(out.String(), "different login attempt") {
		t.Fatalf("expected stale-state hint, got: %s", out.String())
	}
}

func TestReadManualCallbackStopsOnContextDone(t *testing.T) {
	codeCh := make(chan string, 1)
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		readManualCallback(ctx, codeCh, testState, strings.NewReader(""), &out)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readManualCallback did not stop on context cancellation")
	}
}
