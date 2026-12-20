package connector

import (
	"regexp"
	"strings"
)

// AccountErrorSeverity classifies the severity of an agent step error for switching decisions.
type AccountErrorSeverity string

const (
	ErrorSeverityNone         AccountErrorSeverity = "none"
	ErrorSeverityTransient    AccountErrorSeverity = "transient"
	ErrorSeverityQuota        AccountErrorSeverity = "quota"
	ErrorSeverityAuth         AccountErrorSeverity = "auth"
	ErrorSeverityTOSViolation AccountErrorSeverity = "tos_violation"
	ErrorSeverityTerminal     AccountErrorSeverity = "terminal"
)

var resetInRegex = regexp.MustCompile(`(?i)\b(RESETS?|REFRESH(?:ES)?)\s+IN\s+[0-9]+\s*(H\b|HR|HOUR|M\b|MIN|MINUTE|S\b|SEC|SECOND|D\b|DAY)`)

// IsTOSViolationError reports whether the given error code/message/type indicates a TOS/validation/account block.
func IsTOSViolationError(code, message, errType, details string) bool {
	combined := strings.ToUpper(strings.TrimSpace(code + " " + message + " " + errType + " " + details))
	if combined == "" {
		return false
	}
	for _, marker := range []string{
		"VALIDATION_REQUIRED",
		"TOS_VIOLATION",
		"TERMS_OF_SERVICE",
		"ACCOUNT_DISABLED",
		"ACCOUNT_SUSPENDED",
		"ACCOUNT_RESTRICTED",
		"INELIGIBLE",
		"PROMPT_BLOCKED",
	} {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

// ClassifyAccountErrorSeverity determines the severity of an error from its code, message, type, details, and HTTP status.
func ClassifyAccountErrorSeverity(code, message, errType, details string, httpStatus int) AccountErrorSeverity {
	if IsTOSViolationError(code, message, errType, details) {
		return ErrorSeverityTOSViolation
	}
	combined := strings.ToUpper(strings.TrimSpace(code + " " + message + " " + errType + " " + details))
	if combined == "" && httpStatus == 0 {
		return ErrorSeverityNone
	}
	if httpStatus == 429 ||
		strings.Contains(combined, "RESOURCE_EXHAUSTED") ||
		strings.Contains(combined, "QUOTA") ||
		strings.Contains(combined, "USAGE LIMIT") ||
		strings.Contains(combined, "DAILY LIMIT") ||
		strings.Contains(combined, "RATE_LIMIT") ||
		strings.Contains(combined, "EXHAUSTED YOUR CAPACITY") ||
		strings.Contains(combined, "CAPACITY ON THIS") ||
		resetInRegex.MatchString(combined) {
		return ErrorSeverityQuota
	}
	if httpStatus == 401 ||
		strings.Contains(combined, "UNAUTHENTICATED") ||
		strings.Contains(combined, "INVALID_GRANT") ||
		strings.Contains(combined, "AUTH_ERROR") ||
		strings.Contains(combined, "TOKEN_EXPIRED") {
		return ErrorSeverityAuth
	}
	if httpStatus == 403 || strings.Contains(combined, "PERMISSION_DENIED") || strings.Contains(combined, "FORBIDDEN") {
		return ErrorSeverityAuth
	}
	if httpStatus >= 500 ||
		strings.Contains(combined, "UNAVAILABLE") ||
		strings.Contains(combined, "DEADLINE_EXCEEDED") ||
		strings.Contains(combined, "INTERNAL") {
		return ErrorSeverityTransient
	}
	if strings.Contains(combined, "MODEL_NOT_SUPPORTED") || strings.Contains(combined, "MODEL_DISABLED") {
		return ErrorSeverityTerminal
	}
	return ErrorSeverityTerminal
}
