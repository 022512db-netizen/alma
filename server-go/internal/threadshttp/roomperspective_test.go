package threadshttp

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A room message's author (botAuthor) and its hidden-repeat mark
// (personalDuplicateOf) are on the row's metadata column; the message JSON has
// none. yetone, room "all": every teammate's reply read as Alma's, so PM saw
// "my replies '别' twice" and the relay broke.
func TestProjectBotPerspectiveReadsRowMetadata(t *testing.T) {
	msg := func(id, role, text string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("id", id)
		o.Set("role", role)
		p := jsonx.NewObject()
		p.Set("type", "text")
		p.Set("text", text)
		o.Set("parts", []any{p})
		return o
	}
	author := func(id, slug, name string) *jsonx.Object {
		row := jsonx.NewObject()
		ba := jsonx.NewObject()
		ba.Set("botId", id)
		ba.Set("slug", slug)
		ba.Set("name", name)
		row.Set("botAuthor", ba)
		return row
	}
	msgs := []*jsonx.Object{
		msg("u", "user", "挨个说出：别逗你爻光姐笑了"),
		msg("a", "assistant", "别"),
		msg("d", "assistant", "别"),
		msg("p", "assistant", "逗"),
	}
	dup := author("bot_des", "designer", "Designer")
	dup.Set("personalDuplicateOf", "a")
	rowMeta := map[string]*jsonx.Object{
		"a": author("alma", "alma", "Alma"),
		"d": dup,
		"p": author("bot_pm", "product-manager", "Product Manager"),
	}

	texts := func(out []*jsonx.Object) []string {
		var s []string
		for _, m := range out {
			p := m.Val("parts").([]any)[0].(*jsonx.Object)
			s = append(s, m.Val("role").(string)+" "+p.Val("text").(string))
		}
		return s
	}

	// Alma sees its own step as its own, PM's as PM's, and not the hidden repeat.
	got := strings.Join(texts(projectBotPerspective(msgs, rowMeta, "alma", "Owner", false)), " | ")
	want := "user 挨个说出：别逗你爻光姐笑了 | assistant 别 | user [Product Manager (@product-manager)]: 逗"
	if got != want {
		t.Fatalf("alma's view:\n got %s\nwant %s", got, want)
	}
	// PM sees Alma's step attributed and only its own 逗 as its own.
	got = strings.Join(texts(projectBotPerspective(msgs, rowMeta, "bot_pm", "Owner", false)), " | ")
	want = "user 挨个说出：别逗你爻光姐笑了 | user [Alma (@alma)]: 别 | assistant 逗"
	if got != want {
		t.Fatalf("pm's view:\n got %s\nwant %s", got, want)
	}
	// The developer, who has not spoken, sees both steps from their authors.
	got = strings.Join(texts(projectBotPerspective(msgs, rowMeta, "bot_dev", "Owner", false)), " | ")
	want = "user 挨个说出：别逗你爻光姐笑了 | user [Alma (@alma)]: 别 | user [Product Manager (@product-manager)]: 逗"
	if got != want {
		t.Fatalf("dev's view:\n got %s\nwant %s", got, want)
	}
}
