package telemetry

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"switchacc/internal/engines/antigravity/connector"
)

var validationURLRegex = regexp.MustCompile(`https://[^\s"<>]+`)

// QuotaFetchError describes a structured error returned by a Cloud Code API endpoint.
type QuotaFetchError struct {
	Code          int    `json:"code"`
	Message       string `json:"message"`
	ErrorKind     string `json:"error_kind,omitempty"`
	ValidationURL string `json:"validation_url,omitempty"`
}

func (e *QuotaFetchError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("HTTP %d", e.Code)
}

func isGoogleHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "google.com" || strings.HasSuffix(h, ".google.com")
}

// FormatGoogleValidationURL appends authuser/login_hint/Email parameters to a Google validation URL when possible.
func FormatGoogleValidationURL(rawURL, email string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	email = strings.TrimSpace(email)
	if email == "" {
		return trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || !isGoogleHost(u.Hostname()) {
		return trimmed
	}
	host := strings.ToLower(u.Hostname())
	q := u.Query()
	if host == "accounts.google.com" {
		if cont := strings.TrimSpace(q.Get("continue")); cont != "" {
			q.Set("continue", FormatGoogleValidationURL(cont, email))
		}
		if q.Get("login_hint") == "" {
			q.Set("login_hint", email)
		}
		if q.Get("Email") == "" {
			q.Set("Email", email)
		}
		if q.Get("authuser") == "" {
			q.Set("authuser", email)
		}
	} else {
		if q.Get("authuser") == "" {
			q.Set("authuser", email)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func extractValidationURLFromText(text string) string {
	match := validationURLRegex.FindString(text)
	if match == "" {
		return ""
	}
	return strings.TrimRight(match, ".,;)")
}

func classifyGoogleAPIErrorKind(statusCode int, existingKind, message, apiStatus, validationURL string) string {
	upper := strings.ToUpper(strings.TrimSpace(message + " " + existingKind + " " + apiStatus))
	switch {
	case strings.Contains(upper, "VALIDATION_REQUIRED") || strings.Contains(upper, "VERIFY YOUR ACCOUNT") || strings.TrimSpace(validationURL) != "":
		return "VALIDATION_REQUIRED"
	case connector.IsTOSViolationError(existingKind, message, apiStatus, ""):
		return "TOS_VIOLATION"
	case strings.Contains(upper, "SUBSCRIPTION_REQUIRED") || strings.Contains(upper, "VALID LICENSE") || strings.Contains(upper, "#3501"):
		return "SUBSCRIPTION_REQUIRED"
	case statusCode == 401 || strings.Contains(upper, "UNAUTHENTICATED"):
		return "UNAUTHENTICATED"
	case statusCode == 403 || strings.Contains(upper, "PERMISSION_DENIED") || strings.Contains(upper, "FORBIDDEN"):
		return "FORBIDDEN"
	default:
		if strings.TrimSpace(existingKind) != "" {
			return strings.TrimSpace(existingKind)
		}
		return "HTTP_ERROR"
	}
}

// ParseGoogleAPIErrorWithEmail extracts a structured QuotaFetchError from a Google API JSON error body.
func ParseGoogleAPIErrorWithEmail(statusCode int, body []byte, email string) *QuotaFetchError {
	out := &QuotaFetchError{
		Code: statusCode,
	}
	var envelope struct {
		Error struct {
			Code    int              `json:"code"`
			Message string           `json:"message"`
			Status  string           `json:"status"`
			Details []map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && (envelope.Error.Message != "" || envelope.Error.Status != "") {
		if envelope.Error.Code != 0 {
			out.Code = envelope.Error.Code
		}
		out.Message = strings.TrimSpace(envelope.Error.Message)
		for _, d := range envelope.Error.Details {
			if reason, ok := d["reason"].(string); ok && strings.TrimSpace(reason) != "" {
				out.ErrorKind = strings.TrimSpace(reason)
			}
			if meta, ok := d["metadata"].(map[string]any); ok {
				for _, k := range []string{"validation_url", "validationUrl", "url"} {
					if v, ok := meta[k].(string); ok && strings.TrimSpace(v) != "" {
						out.ValidationURL = FormatGoogleValidationURL(v, email)
					}
				}
			}
		}
		if out.ValidationURL == "" {
			if extracted := extractValidationURLFromText(out.Message); extracted != "" {
				out.ValidationURL = FormatGoogleValidationURL(extracted, email)
			}
		}
		out.ErrorKind = classifyGoogleAPIErrorKind(out.Code, out.ErrorKind, out.Message, envelope.Error.Status, out.ValidationURL)
		return out
	}
	out.Message = strings.TrimSpace(string(body))
	if out.ValidationURL == "" {
		if extracted := extractValidationURLFromText(out.Message); extracted != "" {
			out.ValidationURL = FormatGoogleValidationURL(extracted, email)
		}
	}
	if len(out.Message) > 256 {
		out.Message = out.Message[:256]
	}
	out.ErrorKind = classifyGoogleAPIErrorKind(out.Code, "", out.Message, "", out.ValidationURL)
	return out
}
