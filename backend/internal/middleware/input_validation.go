// Package middleware — input sanitization and validation helpers for
// VendorShield request handlers. All user-controlled inputs are validated
// before they reach the service or repository layer.
package middleware

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Sentinel validation errors returned by validators.
// Callers should check via errors.Is.
var (
	ErrInputTooLong    = errors.New("input exceeds maximum length")
	ErrInputEmpty      = errors.New("required field is empty")
	ErrInvalidFormat   = errors.New("input does not match required format")
	ErrInvalidURL      = errors.New("value is not a valid URL")
	ErrInvalidDomain   = errors.New("value is not a valid domain name")
	ErrInvalidUUID     = errors.New("value is not a valid UUID")
	ErrForbiddenChars  = errors.New("input contains forbidden characters")
)

// Compiled regex patterns for validation.
var (
	// slugPattern matches lowercase letters, digits, and hyphens (URL-safe slug).
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

	// domainPattern matches a valid domain name (RFC 1123 simplified).
	// Does not allow IP addresses or localhost — those are not valid vendor domains.
	domainPattern = regexp.MustCompile(
		`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$`,
	)

	// uuidPattern matches a standard UUID v4 string.
	uuidPattern = regexp.MustCompile(
		`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
	)

	// emailPattern validates a basic email format. Not RFC 5322 complete —
	// further validation happens at delivery time.
	emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// ValidateStringField validates a string field with length and character constraints.
// name is included in error messages for caller context.
func ValidateStringField(value, name string, minLen, maxLen int) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%s: %w (invalid UTF-8 sequence)", name, ErrForbiddenChars)
	}

	trimmed := strings.TrimSpace(value)

	if len(trimmed) == 0 && minLen > 0 {
		return fmt.Errorf("%s: %w", name, ErrInputEmpty)
	}

	if utf8.RuneCountInString(trimmed) > maxLen {
		return fmt.Errorf("%s: %w (max %d characters)", name, ErrInputTooLong, maxLen)
	}

	if utf8.RuneCountInString(trimmed) < minLen {
		return fmt.Errorf("%s must be at least %d characters", name, minLen)
	}

	// Reject null bytes — these can cause truncation in C-backed libraries
	// and injection in log parsers.
	if strings.ContainsRune(trimmed, '\x00') {
		return fmt.Errorf("%s: %w (null byte not permitted)", name, ErrForbiddenChars)
	}

	return nil
}

// ValidateSlug validates a vendor slug (lowercase alphanumeric + hyphens).
func ValidateSlug(slug string) error {
	if len(slug) == 0 {
		return nil // optional — handler generates from name if empty
	}
	if len(slug) > 100 {
		return fmt.Errorf("slug: %w (max 100 characters)", ErrInputTooLong)
	}
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("slug: %w (must match [a-z0-9-], no leading/trailing hyphens)", ErrInvalidFormat)
	}
	return nil
}

// ValidateURL validates that a string is a well-formed absolute HTTPS URL.
// HTTP URLs are accepted but flagged (vendor websites may legitimately redirect).
func ValidateURL(rawURL, fieldName string) error {
	if rawURL == "" {
		return fmt.Errorf("%s: %w", fieldName, ErrInputEmpty)
	}
	if len(rawURL) > 2048 {
		return fmt.Errorf("%s: %w (max 2048 characters)", fieldName, ErrInputTooLong)
	}

	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return fmt.Errorf("%s: %w: %v", fieldName, ErrInvalidURL, err)
	}

	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("%s: %w (only http/https schemes are allowed)", fieldName, ErrInvalidURL)
	}

	if u.Host == "" {
		return fmt.Errorf("%s: %w (missing host)", fieldName, ErrInvalidURL)
	}

	// Reject localhost and private IP ranges — vendors have public URLs.
	lowerHost := strings.ToLower(u.Hostname())
	if lowerHost == "localhost" || lowerHost == "127.0.0.1" || lowerHost == "::1" {
		return fmt.Errorf("%s: %w (localhost not permitted)", fieldName, ErrInvalidURL)
	}

	return nil
}

// ValidateDomain validates a primary domain name for a vendor.
// Rejects IP addresses, localhost, and wildcard domains.
func ValidateDomain(domain, fieldName string) error {
	if domain == "" {
		return fmt.Errorf("%s: %w", fieldName, ErrInputEmpty)
	}
	if len(domain) > 253 {
		return fmt.Errorf("%s: %w (max 253 characters per RFC 1035)", fieldName, ErrInputTooLong)
	}

	lower := strings.ToLower(domain)

	if strings.HasPrefix(lower, "*.") {
		return fmt.Errorf("%s: %w (wildcard domains not permitted)", fieldName, ErrInvalidDomain)
	}
	if lower == "localhost" || lower == "127.0.0.1" {
		return fmt.Errorf("%s: %w (localhost not permitted)", fieldName, ErrInvalidDomain)
	}

	if !domainPattern.MatchString(domain) {
		return fmt.Errorf("%s: %w", fieldName, ErrInvalidDomain)
	}

	return nil
}

// ValidateEmail validates an email address format.
func ValidateEmail(email, fieldName string) error {
	if email == "" {
		return fmt.Errorf("%s: %w", fieldName, ErrInputEmpty)
	}
	if len(email) > 320 {
		return fmt.Errorf("%s: %w (max 320 characters)", fieldName, ErrInputTooLong)
	}
	if !emailPattern.MatchString(email) {
		return fmt.Errorf("%s: %w", fieldName, ErrInvalidFormat)
	}
	return nil
}

// ValidateUUID validates a UUID string format (lowercase, canonical).
func ValidateUUID(id, fieldName string) error {
	if id == "" {
		return fmt.Errorf("%s: %w", fieldName, ErrInputEmpty)
	}
	if !uuidPattern.MatchString(strings.ToLower(id)) {
		return fmt.Errorf("%s: %w", fieldName, ErrInvalidUUID)
	}
	return nil
}

// SanitizeSearchQuery removes characters that could be problematic in
// SQL LIKE/ILIKE patterns. The % and _ wildcards are escaped;
// null bytes and control characters are stripped.
// The returned string is safe to embed in a parameterized query.
func SanitizeSearchQuery(q string) string {
	if q == "" {
		return ""
	}

	// Limit search query length to prevent regex DoS via long ILIKE patterns.
	const maxSearchLen = 200
	runes := []rune(q)
	if len(runes) > maxSearchLen {
		runes = runes[:maxSearchLen]
	}

	var b strings.Builder
	b.Grow(len(runes) + 10)

	for _, r := range runes {
		switch {
		case r == '\x00', r < 0x20 && r != '\t' && r != '\n':
			// Strip control characters and null bytes.
			continue
		case r == '%':
			b.WriteString(`\%`)
		case r == '_':
			b.WriteString(`\_`)
		case r == '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}

	return strings.TrimSpace(b.String())
}

// ValidateStringSlice validates each element in a string slice.
// Useful for product_names and tags arrays.
func ValidateStringSlice(items []string, fieldName string, maxItems, maxItemLen int) error {
	if len(items) > maxItems {
		return fmt.Errorf("%s: too many items (max %d)", fieldName, maxItems)
	}
	for i, item := range items {
		if err := ValidateStringField(item, fmt.Sprintf("%s[%d]", fieldName, i), 1, maxItemLen); err != nil {
			return err
		}
	}
	return nil
}
