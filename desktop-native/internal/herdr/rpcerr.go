package herdr

import "strings"

// rpcErrText is the message and code of an /api/herdr/rpc error answer.
// One without a message used to read only "herdr error", which says neither
// what failed nor why (Discord: Sloan, creating a workspace): the code and
// the method now come with it, and an error given as a bare string (an
// HTTP error page's JSON, an older server) is that string.
func rpcErrText(e any, method string) (msg, code string) {
	switch v := e.(type) {
	case string:
		msg = strings.TrimSpace(v)
	case map[string]any:
		msg, _ = v["message"].(string)
		msg = strings.TrimSpace(msg)
		code, _ = v["code"].(string)
	}
	if msg != "" {
		return msg, code
	}
	msg = "herdr error"
	if code != "" && code != "error" {
		msg += " (" + code + ")"
	}
	if method != "" {
		msg += " in " + method
	}
	return msg, code
}
