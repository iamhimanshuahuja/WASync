package campaigns

import "testing"

func TestNormalizePhone(t *testing.T) {
	for _, c := range []struct{ in, cc, want string }{
		{"+91 98765-43210", "", "+919876543210"},
		{"0091 98765 43210", "91", "+919876543210"},
		{"98765 43210", "91", "+919876543210"},
		{"098765 43210", "+91", "+919876543210"},
		{"919876543210", "91", "+919876543210"},
		{"(415) 555-0132", "1", "+14155550132"},
		{"9876543210", "", ""},
		{"abc", "91", ""},
	} {
		got, err := NormalizePhone(c.in, c.cc)
		if got != c.want || (c.want == "") != (err != nil) {
			t.Errorf("%q cc=%q: got %q, %v; want %q", c.in, c.cc, got, err, c.want)
		}
	}
}
