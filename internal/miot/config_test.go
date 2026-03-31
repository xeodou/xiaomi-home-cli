package miot

import "testing"

func TestNormalizeRedirectURIDefaultsToLocalhost8000(t *testing.T) {
	if got := normalizeRedirectURI(""); got != DefaultRedirectURI {
		t.Fatalf("normalizeRedirectURI(\"\") = %q, want %q", got, DefaultRedirectURI)
	}
}

func TestNormalizeRedirectURIMigratesOldLocalDefault(t *testing.T) {
	if got := normalizeRedirectURI("http://127.0.0.1:8788/callback"); got != DefaultRedirectURI {
		t.Fatalf("normalizeRedirectURI(old default) = %q, want %q", got, DefaultRedirectURI)
	}
}

func TestNormalizeRedirectURIPreservesMijiaTech(t *testing.T) {
	if got := normalizeRedirectURI(MijiaTechRedirect); got != MijiaTechRedirect {
		t.Fatalf("normalizeRedirectURI(mijia-tech) = %q, want %q", got, MijiaTechRedirect)
	}
}
