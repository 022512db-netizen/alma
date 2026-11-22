//go:build e2e

package app

import (
	"encoding/json"
	"testing"
	"time"
)

// msgMdCases are the md fork's replies, a thread each: links with their
// favicons and chips, math, Mermaid flowcharts and sequence diagrams,
// infographics and Strudel.
var msgMdCases = []struct{ name, ask, reply string }{
	{"links", "Where can I read more?", "Sources:\n\n- [The Go blog](https://go.dev/blog) on generics\n- https://github.com/golang/go/issues/43651\n- https://developer.mozilla.org/en-US/docs/Web/CSS/Reference/Properties/font-variant-numeric/very-long-page-name\n- [a relative link](docs/readme.md) and [mail](mailto:x@example.com)\n\nInline: see https://alma.now for details, or [Wikipedia](https://en.wikipedia.org/wiki/Markdown)."},
	{"math", "Show me some math.", "Euler: $e^{i\\pi} + 1 = 0$, and a fraction $\\frac{a+b}{2}$ with $x_i^2$ and $\\sqrt{x^2+y^2}$ inline.\n\n$$\n\\int_0^\\infty e^{-x^2}\\,dx = \\frac{\\sqrt{\\pi}}{2}\n$$\n\n$$\n\\sum_{n=1}^{\\infty} \\frac{1}{n^2} = \\frac{\\pi^2}{6}, \\quad A = \\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}\n$$\n\n$$\nf(x) = \\begin{cases} x^2 & x \\ge 0 \\\\ -x & x < 0 \\end{cases}\n$$\n\nUnknown: $$\\foobarcmd{x}$$"},
	// Discord: WSFcloud — \notin was unknown, and the whole block fell
	// back to TeX source in mono.
	{"mathwsf", "Count the characters.", "By orthogonality:\n\n$$\nN = \\frac{1}{f} \\sum_{g\\notin\\Phi} \\sum_{\\chi\\in\\hat G} \\chi(g)\\, w(g) \\overline{\\chi(h)}\n$$\n\n$$\n\\begin{aligned} \\left\\| \\hat{f} \\right\\|_2^2 &= \\sum_{\\xi \\in \\mathbb{Z}_p} \\bigl|\\hat f(\\xi)\\bigr|^2 \\\\ &= \\operatorname{Var}(X) + \\prod_{i=1}^{n} \\tilde{a}_i \\bar b_i \\end{aligned}\n$$\n\n$$\n\\mathfrak{g} \\cong \\mathfrak{sl}_2, \\quad \\varphi \\notin \\mathcal{O}_K^\\times, \\quad \\binom{n}{k} \\equiv \\prod_i \\binom{n_i}{k_i} \\pmod p\n$$"},
	{"flow", "Draw the login flow.", "```mermaid\nflowchart TD\n    A[User opens app] --> B{Signed in?}\n    B -->|Yes| C[Show threads]\n    B -->|No| D(Sign-in page)\n    D --> E([OAuth provider])\n    E -.-> F[(Session store)]\n    F ==> C\n    C --> G((Done))\n```\n\nAnd left to right:\n\n```mermaid\ngraph LR\n  Draft --> Review --> Merge\n  Review -- changes --> Draft\n```"},
	{"seq", "And the request sequence?", "```mermaid\nsequenceDiagram\n    actor U as User\n    participant A as App\n    participant S as Server\n    U->>A: Send message\n    A->>S: POST /api/chat\n    loop Streaming\n        S-->>A: chunk\n    end\n    Note right of S: tokens are counted\n    alt ok\n        A-->>U: Render reply\n    else failed\n        A--xU: Show error\n    end\n```"},
	{"ig", "Make an infographic.", "```infographic\ninfographic list-row-simple-horizontal-arrow\ndata\n  title Release steps\n  items\n    - label Plan\n      desc Scope the work\n    - label Build\n      desc Write the code\n    - label Ship\n      desc Publish it\n```\n\n```infographic\ninfographic chart-pie-plain-text\ndata\n  title Traffic\n  items\n    - label Search\n      value 45\n    - label Direct\n      value 30\n    - label Social\n      value 25\n```"},
	// Everything an assistant writes when asked for every syntax it knows
	// (X: pancraslu89217, where the iOS chat showed much of it as source).
	{"gaps", "Show every Markdown syntax.", "粗体、**粗体**、*斜体*、***粗斜体***、~~删除线~~、`行内代码`。\n\n也可以用 __粗体__ 和 _斜体_。\n\n[行内链接](https://example.com)、[引用式链接][gfm]、隐式 [gfm][]。\n\n[gfm]: https://github.github.com/gfm/\n\n> 这是引用。\n> 引用里可以有**粗体**和`代码`。\n\n- [x] 已完成的任务\n- [ ] 没完成的任务\n\n    这是缩进代码块\n    第二行\n\n脚注在这句话后面。[^note] 还有一个[^1]。\n\n[^1]: 脚注内容，能放 `代码` 和 **格式**。\n[^note]: 具名脚注。\n\n<kbd>Cmd</kbd> + <kbd>K</kbd>\n\nH<sub>2</sub>O 和 E = mc<sup>2</sup>\n\n<mark>高亮</mark> 和 <ins>下划线插入</ins>、<u>下划线</u>\n\n<abbr title=\"CommonMark\">CM</abbr> 是一种规范。\n\n第三行。<br>第四行靠 <br> 换行。\n\n<details>\n<summary>点开才看见的折叠内容</summary>\n\n折叠里面也可以写 **Markdown**。\n\n</details>\n\n行内公式 $E = mc^2$，块级公式：\n\n$$ \\int_0^1 x^2 \\, dx = \\frac{1}{3} $$\n\n> [!NOTE]\n> 这是 GitHub 风格的注意框。\n\n> [!TIP]\n> 提示框。\n\n> [!IMPORTANT]\n> 重要。\n\n> [!WARNING]\n> 警告。\n\n> [!CAUTION]\n> 小心。"},
	{"strudel", "Make a beat.", "Here's a groove:\n\n```strudel\nstack(\n  s(\"bd*2 [~ bd] sd ~\"),\n  s(\"hh*8\").gain(.4),\n  note(\"<c2 eb2 g2 bb1>\").s(\"sawtooth\").lpf(800)\n).cpm(30)\n```"},
}

func msgMdSeed(scheme string) []any {
	var out []any
	for _, k := range msgMdCases {
		id := "msg-md-" + k.name + "-" + scheme
		u, r := id+"-u", id+"-a"
		out = append(out, map[string]any{
			"id": id, "title": "Md " + k.name, "model": "fake:fake-1",
			"metadata":  map[string]any{"activePath": []string{u, r}},
			"createdAt": "2026-10-30T11:00:00.000Z", "updatedAt": "2026-10-30T11:00:20.000Z",
			"messages": []any{
				map[string]any{"id": u, "role": "user", "parts": []any{map[string]any{"type": "text", "text": k.ask}}, "_parentId": nil, "_depth": 0, "_createdAt": "2026-10-30T11:00:00.000Z"},
				map[string]any{"id": r, "role": "assistant", "parts": []any{map[string]any{"type": "step-start"}, map[string]any{"type": "text", "text": k.reply, "state": "done"}}, "_parentId": u, "_depth": 1, "_metadata": map[string]any{"model": "fake:fake-1"}, "_createdAt": "2026-10-30T11:00:02.000Z"},
			},
		})
	}
	return out
}

// TestE2EMsgMd shoots the md fork's Markdown extras in both schemes.
func TestE2EMsgMd(t *testing.T) {
	threads := append(msgMdSeed("light"), msgMdSeed("dark")...)
	seed, _ := json.Marshal(map[string]any{"threads": threads})
	a, p, tt, _ := msgE2EStart(t, string(seed))
	defer a.Close()
	if a.settingsTree == nil {
		a.settingsTree = map[string]any{}
	}
	chat, _ := a.settingsTree["chat"].(map[string]any)
	if chat == nil {
		chat = map[string]any{}
		a.settingsTree["chat"] = chat
	}
	chat["singleDollarTextMath"] = true
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		for _, k := range msgMdCases {
			id := "msg-md-" + k.name + "-" + scheme
			a.msgUI = msgUIState{}
			a.openThread(id)
			p.until(t, id, 10*time.Second, tt, func() bool {
				ts := a.states[id]
				return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
			})
			if k.name == "links" {
				// The favicons: fetched, or missed (the Globe): two
				// sources of 8s each at most.
				tt.Advance(100 * time.Millisecond)
				p.until(t, "favicons", 20*time.Second, tt, func() bool {
					msgFaviconsMu.Lock()
					defer msgFaviconsMu.Unlock()
					for _, f := range msgFavicons {
						if f.src == nil && !f.missed {
							return false
						}
					}
					return len(msgFavicons) > 0
				})
			}
			tt.Move(640, 20)
			tt.Advance(700 * time.Millisecond)
			shot(t, tt, scheme+"-"+k.name)
			if k.name == "gaps" {
				// The <details> opens on its summary; then the reply's top.
				if err := tt.Click("点开才看见的折叠内容"); err != nil {
					t.Fatalf("details summary: %v", err)
				}
				tt.Advance(400 * time.Millisecond)
				shot(t, tt, scheme+"-gaps-open")
				tt.Scroll(800, 400, 0, -100000)
				tt.Advance(400 * time.Millisecond)
				shot(t, tt, scheme+"-gaps-top")
			}
		}
		// The Mermaid toolbar on hover, zoomed in once.
		id := "msg-md-flow-" + scheme
		a.msgUI = msgUIState{}
		a.openThread(id)
		tt.Advance(700 * time.Millisecond)
		for _, st := range msgMdBlocks {
			if st.mer != nil {
				st.zoom = 1.25
			}
		}
		tt.Move(760, 260)
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-flow-hover")
		for _, st := range msgMdBlocks {
			st.zoom, st.panX, st.panY = 1, 0, 0
		}
	}
	// Every case's TeX but the deliberate unknown lays out.
	for _, tex := range []string{`e^{i\pi} + 1 = 0`, `\frac{a+b}{2}`, `\int_0^\infty e^{-x^2}\,dx = \frac{\sqrt{\pi}}{2}`, `\begin{pmatrix} a & b \\ c & d \end{pmatrix}`} {
		if _, ok := mathLayout(tex, 13, true); !ok {
			t.Errorf("math did not lay out: %s", tex)
		}
	}
	if _, ok := mathLayout(`\foobarcmd{x}`, 13, true); ok {
		t.Errorf("an unknown command laid out")
	}
	if _, ok := merParse(msgMdCases[4].reply[len("```mermaid\n"):len(msgMdCases[4].reply)-3], merPalette(paletteLight)); !ok {
		t.Errorf("the sequence diagram did not parse")
	}
}
