package message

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

func TestRenderVariables(t *testing.T) {
	attrs := map[string]string{"city": "Jaipur", "due_amount": "₹1,200", "name": "column called name"}
	for _, c := range []struct{ body, want string }{
		{"Hi {{name}}", "Hi Asha"},
		{"Hi {{ Name }}", "Hi Asha"},
		{"{{city}} / {{attr.city}} / {{City}}", "Jaipur / Jaipur / Jaipur"},
		{"Pay {{Due Amount}} or {{due_amount}}", "Pay ₹1,200 or ₹1,200"},
		{"x{{missing}}y", "xy"},
		{"no vars", "no vars"},
	} {
		if got := Render(c.body, "Asha", attrs); got != c.want {
			t.Errorf("Render(%q) = %q, want %q", c.body, got, c.want)
		}
	}
	if got := AttrKey("  Due Amount (₹) "); got != "due_amount" {
		t.Errorf("AttrKey = %q", got)
	}
}
