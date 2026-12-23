package message

import "testing"

func TestClassifyReply(t *testing.T) {
	for text, want := range map[string]Reply{
		"STOP": ReplyStop, " Stop. ": ReplyStop, "\"stop\"": ReplyStop, "Opt-out": ReplyStop, "बंद करो!": ReplyStop, "UNSUBSCRIBE": ReplyStop,
		"start": ReplyStart, "": ReplyOther, "stop by the shop at 5": ReplyOther, "don't stop": ReplyOther, "ok": ReplyOther,
	} {
		if got := ClassifyReply(text); got != want {
			t.Errorf("%q: %v want %v", text, got, want)
		}
	}
}
