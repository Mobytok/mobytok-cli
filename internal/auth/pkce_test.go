package auth

import "testing"

func TestGeneratePKCE(t *testing.T) {
	p, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE failed: %v", err)
	}
	if len(p.Verifier) < 43 {
		t.Fatalf("verifier too short: %d", len(p.Verifier))
	}
	if len(p.Challenge) != 43 {
		t.Fatalf("unexpected S256 challenge length: %d", len(p.Challenge))
	}
	if p.Challenge != ChallengeS256(p.Verifier) {
		t.Fatalf("challenge does not match verifier")
	}
	if len(p.State) < 16 {
		t.Fatalf("state too short: %d", len(p.State))
	}
}
