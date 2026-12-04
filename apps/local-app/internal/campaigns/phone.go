package campaigns

import "github.com/iamhimanshuahuja/wasync/apps/local-app/pkg/message"

// NormalizePhone turns what people type into E.164; see message.NormalizePhone.
func NormalizePhone(raw, defaultCC string) (string, error) {
	return message.NormalizePhone(raw, defaultCC)
}
