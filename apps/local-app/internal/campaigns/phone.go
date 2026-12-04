package campaigns

import "strings"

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
	if !e164.MatchString(p) {
		return "", ErrInvalidPhone
	}
	return p, nil
}
