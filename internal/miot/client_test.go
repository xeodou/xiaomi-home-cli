package miot

import "testing"

func TestRequestHeadersUsesBearerNoSpace(t *testing.T) {
	client := &Client{
		host:            "example.com",
		clientSecretB64: "secret",
		accessToken:     "token-value",
	}

	headers := client.requestHeaders()
	// Xiaomi's MiOT API requires "Bearer<token>" (no space), non-standard per RFC 6750.
	if got, want := headers["Authorization"], "Bearertoken-value"; got != want {
		t.Fatalf("Authorization header = %q, want %q", got, want)
	}
}

func TestIsPassportValidateTokenError(t *testing.T) {
	err := &tokenExchangeError{
		StatusCode:  401,
		PayloadCode: 9,
		Message:     "passport validate token fail, code:96008",
		Body:        `{"code":9,"message":"passport validate token fail, code:96008"}`,
	}
	if !IsPassportValidateTokenError(err) {
		t.Fatal("expected passport validate token error to be detected")
	}
}
