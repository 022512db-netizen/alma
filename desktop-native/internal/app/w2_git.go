package app

import (
	"errors"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// w2MergeErrText is GitPRSection's merge error: the server's own
// message when it gave one (result.error or a thrown error's message),
// else failedMergePR — including a success:false reply with no message.
func w2MergeErrText(err error) string {
	fallback := i18n.T("artifactsUi.failedMergePR", "Failed to merge PR")
	var ae *api.Error
	if errors.As(err, &ae) {
		if ae.Message == "" {
			return fallback
		}
		return ae.Message
	}
	return errText(err, fallback)
}
