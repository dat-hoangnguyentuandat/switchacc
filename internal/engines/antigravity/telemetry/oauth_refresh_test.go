package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"switchacc/internal/engines/antigravity/connector"
	"switchacc/internal/engines/antigravity/model"
)

func TestQuotaRefreshFailureClassification(t *testing.T) {
	for _, tc := range []struct{ code, status string }{
		{"unauthorized_client", QuotaStatusError},
		{"invalid_client", QuotaStatusError},
		{"invalid_scope", QuotaStatusError},
		{"invalid_grant", QuotaStatusUnauthorized},
	} {
		t.Run(tc.code, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprintf(w, `{"error":%q}`, tc.code)
			}))
			defer s.Close()
			client := NewQuotaClient(connector.NewGoogleOAuthRefresher("", "", s.URL, s.Client()))
			tok := &model.TokenData{Unified: true, RefreshToken: "saved"}
			data, updated, err := client.RetrieveUserQuotaWithToken(context.Background(), "test@example.com", tok)
			if err == nil || data == nil || data.Status != tc.status || !strings.Contains(data.ErrorMessage, tc.code) || isOAuthRequiredQuota(data) != (tc.status == QuotaStatusUnauthorized) {
				t.Fatalf("unexpected classification for %s: %v", tc.code, err)
			}
			if updated == nil || updated.RefreshToken != "saved" || !updated.Unified {
				t.Fatal("saved grant lost on failure")
			}
		})
	}
}
