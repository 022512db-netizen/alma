//go:build contract

package contract

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
)

// TestSearchCJK pins GET /api/search/threads for CJK queries against a
// golden recorded from Node (tokenizeForSearch: jieba-wasm's cut(run, true),
// the words joined by spaces, each a quoted FTS term). The rows are seeded
// into messages_fts in tokenizeForIndex's form, so a query only finds them
// when it is segmented the same way: 自然语言处理 → 自然语言 处理, 迁移失败 →
// 迁移 失败, 한국어 → 한 국 어, a CJK run glued to Latin text split off it.
// 今天天气 is one jieba word and finds nothing; the title LIKE takes the raw
// query. Each query carries the test's token, so other tests' rows stay out.
//
// In go mode the server log shows whether Go served the queries: no
// "[search] CJK query deferred" line, unless ALMA_NODE_SEARCH_CJK=1 or
// ALMA_NODE_JIEBA=1, which must defer every one of them.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestSearchCJK sh scripts/contract.sh node
func TestSearchCJK(t *testing.T) {
	// route: GET /api/search/threads
	c := newClient(t)
	db := ctDB(t)
	tok := mcToken("ctcjk")
	a, b := mcToken("ctcja"), mcToken("ctcjb")
	norm := strings.NewReplacer(tok, "<tok>", a, "<a>", b, "<b>")

	texts := []string{
		tok + " 我们今天讨论了自然语言处理的分词问题",
		tok + " 数据库迁移失败了 see the log",
		tok + " 搜索结果不准确",
		tok + " 한국어 검색",
	}
	index := []string{
		tok + "  我们 今天 讨论 了 自然语言 处理 的 分词 问题",
		tok + "  数据库 迁移 失败 了  see the log",
		tok + "  搜索 结果 不 准确",
		tok + "  한 국 어   검 색",
	}
	mcImportThread(t, c, map[string]any{"id": a, "title": "CJK " + tok + " 会议纪要", "createdAt": "2020-01-01T00:00:00.000Z",
		"updatedAt": "2020-01-02T00:00:00.000Z", "messages": mcConversation(a+"m", texts...)})
	mcImportThread(t, c, map[string]any{"id": b, "title": "CJK B", "createdAt": "2020-01-01T00:00:00.000Z",
		"updatedAt": "2020-01-03T00:00:00.000Z", "messages": mcConversation(b+"m", tok+" 东京都的天气很好")})
	ctExec(t, db, `DELETE FROM messages_fts WHERE thread_id IN (?, ?)`, a, b)
	for i, content := range index {
		ctExec(t, db, `INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, a+"m0"+string(rune('0'+i)), a, content)
	}
	ctExec(t, db, `INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, b+"m00", b, tok+"  东京都 的 天气 很 好")
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM messages_fts WHERE thread_id IN (?, ?)`, a, b) })

	from := 0
	if b24HasLog(t) {
		from = len(b24Log(t))
	}
	queries := []string{
		tok + " 自然语言处理",
		tok + " 分词问题",
		tok + " 迁移失败",
		tok + "数据库",
		tok + " 搜索结果",
		tok + " 한국어",
		tok + " 东京都天气",
		tok + " 今天天气",
		"CJK " + tok + " 会议纪要",
		tok + " 自然语言处理 log",
	}
	var lines []string
	for _, q := range queries {
		list := c.get("/api/search/threads?hits=2&q=" + url.QueryEscape(q)).Want(200).Arr()
		lines = append(lines, "q "+norm.Replace(q))
		for _, r := range list {
			o := r.(map[string]any)
			var mids []string
			for _, m := range o["messages"].([]any) {
				mids = append(mids, norm.Replace(str(dig(m, "id"))))
			}
			hits, _ := json.Marshal(o["hits"])
			lines = append(lines, "  "+norm.Replace(str(o["id"]))+" "+norm.Replace(str(o["title"]))+
				" matchCount="+string(cjkJSON(o["matchCount"]))+" messages="+strings.Join(mids, ","))
			lines = append(lines, "  hits "+norm.Replace(string(hits)))
		}
	}
	goldenCompare(t, "search_cjk.golden", lines)

	if ctServer() != "go" || !b24HasLog(t) {
		return
	}
	log := b24Log(t)[from:]
	deferred := strings.Count(log, "[search] CJK query deferred to Node")
	if os.Getenv("ALMA_NODE_SEARCH_CJK") == "1" || os.Getenv("ALMA_NODE_JIEBA") == "1" {
		if deferred < len(queries) {
			t.Fatalf("kill switch on: %d CJK deferrals for %d queries", deferred, len(queries))
		}
		t.Logf("kill switch: %d CJK queries deferred to Node", deferred)
	} else if deferred != 0 {
		t.Fatalf("go mode: %d CJK queries deferred to Node", deferred)
	}
}

func cjkJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
