package connector

import (
	"encoding/json"
	"testing"
)

func TestReadAuthenticatedAccountProviderFlag(t *testing.T) {
	for _, flag := range []string{"true", "false"} {
		email, plan, err := parseAccountRead(json.RawMessage(`{"account":{"type":"chatgpt","email":"test@example.invalid","planType":"pro"},"requiresOpenaiAuth":` + flag + `}`))
		if err != nil || email != "test@example.invalid" || plan != "pro" {
			t.Fatalf("%v %s %s", err, email, plan)
		}
	}
	for _, raw := range []string{`{"account":null,"requiresOpenaiAuth":true}`, `{"account":{"type":"apiKey","email":"test@example.invalid"}}`, `{"account":{"type":"chatgpt","email":null}}`} {
		if _, _, err := parseAccountRead(json.RawMessage(raw)); err == nil {
			t.Fatal("invalid account accepted")
		}
	}
}
