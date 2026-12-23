package message

import (
	"strings"
	"unicode"
)

type Reply int

const (
	ReplyOther Reply = iota
	ReplyStop        // the person doesn't want messages any more
	ReplyStart       // the person wants them again
)

var replies = map[string]Reply{
	"stop": ReplyStop, "stop all": ReplyStop, "stopall": ReplyStop, "unsubscribe": ReplyStop, "opt out": ReplyStop, "optout": ReplyStop,
	"बंद": ReplyStop, "बंद करो": ReplyStop, "बंद करें": ReplyStop, "रोकें": ReplyStop, "band karo": ReplyStop,
	"start": ReplyStart, "unstop": ReplyStart, "subscribe": ReplyStart, "शुरू": ReplyStart, "शुरू करें": ReplyStart,
}

// ClassifyReply recognises opt-out and opt-in replies. Only a message that is
// nothing but the keyword counts, so "stop by the shop at 5" doesn't.
func ClassifyReply(text string) Reply {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	})
	return replies[strings.Join(words, " ")]
}
