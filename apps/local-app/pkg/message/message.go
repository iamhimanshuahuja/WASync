// Package message holds the pure rules shared by the desktop app and the cloud
// service: phone numbers to E.164 and template rendering.
package message

import (
	"errors"
	"regexp"
	"strings"
)

var ErrInvalidPhone = errors.New("phone must be in E.164 format, e.g. +919876543210")

var e164 = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)

// IsE164 reports whether p is +<country><number>.
func IsE164(p string) bool { return e164.MatchString(p) }

var placeholder = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.]+)\s*\}\}`)

// Render substitutes {{name}} and {{attr.key}}. Unknown keys render empty.
func Render(body, name string, attrs map[string]string) string {
	return placeholder.ReplaceAllStringFunc(body, func(m string) string {
		key := placeholder.FindStringSubmatch(m)[1]
		if key == "name" {
			return name
		}
		if k, ok := strings.CutPrefix(key, "attr."); ok {
			return attrs[k]
		}
		return ""
	})
}

// NormalizePhone turns what people type or export from spreadsheets into
// E.164 (+<country><number>). defaultCC (e.g. "91") is used for national
// numbers without a country code; a leading trunk 0 is dropped.
//
//	"+91 98765-43210" -> "+919876543210"
//	"0091 98765 43210" -> "+919876543210"
//	"98765 43210", cc 91 -> "+919876543210"
//	"098765 43210", cc 91 -> "+919876543210"
//	"919876543210", cc 91 -> "+919876543210"
func NormalizePhone(raw, defaultCC string) (string, error) {
	s := strings.TrimSpace(raw)
	plus := strings.HasPrefix(s, "+")
	var d strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d.WriteRune(r)
		}
	}
	digits := d.String()
	cc := strings.TrimLeft(strings.TrimSpace(defaultCC), "+")
	switch {
	case plus:
	case strings.HasPrefix(digits, "00"):
		digits = digits[2:]
	case cc != "" && strings.HasPrefix(digits, cc) && len(digits) > len(cc)+8:
		// already has the country code, just no '+'
	case cc != "":
		digits = cc + strings.TrimLeft(digits, "0")
	default:
		return "", ErrInvalidPhone // no country code and no default to add
	}
	p := "+" + digits
	if !IsE164(p) {
		return "", ErrInvalidPhone
	}
	return p, nil
}
