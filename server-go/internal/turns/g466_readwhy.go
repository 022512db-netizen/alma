package turns

// G466: "go turn tool Read" woke Node with no why. Each Read hand-off now
// names itself, and a file that is not UTF-8 (GBK text, a binary) is read
// in Go as Node's buffer.toString('utf8') reads it.

import (
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// readNodeWhy is why Read's input is Node's before the tool runs ("": Go's).
func readNodeWhy(in *jsjson.Object) string {
	fp, ok := stringField(in, "file_path")
	if !ok {
		return "read path not a string"
	}
	if asciiFold(fp) {
		return "read path folds"
	}
	if !imageFileRe.MatchString(fp) {
		return ""
	}
	if ext := strings.ToLower(nodeExtname(fp)); readImageExts[ext] && !readImageInGo(ext) {
		return "read image not Go's"
	}
	return ""
}
