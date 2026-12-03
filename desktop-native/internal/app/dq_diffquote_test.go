package app

import "testing"

func TestDqQuoteOf(t *testing.T) {
	f := artGParseSingle("diff --git a/src/main.ts b/src/main.ts\n--- a/src/main.ts\n+++ b/src/main.ts\n" +
		"@@ -1,7 +1,7 @@\n-import { greet } from './util';\n+import { greet, bye } from './util';\n \n // Entry point.\n" +
		" export function main(name: string): number {\n     const msg = greet(name);\n-    console.log(msg);\n+    console.log(msg, bye(name));\n" +
		"     return msg.length;\n@@ -20,2 +20,3 @@ x\n a\n+b\n c\n")
	num := dqNumber("src/main.ts", f.chunks)
	// rows 5..8 of the first hunk: const msg, -console.log, +console.log, return
	text, start, end, diff := dqQuoteOf(num[0][5:9])
	if !diff || start != 5 || end != 7 {
		t.Errorf("diff quote L%d-%d diff=%v", start, end, diff)
	}
	if want := "     const msg = greet(name);\n-    console.log(msg);\n+    console.log(msg, bye(name));\n     return msg.length;"; text != want {
		t.Errorf("diff quote %q", text)
	}
	// the added line alone: the file's line 6, as the file has it
	text, start, end, diff = dqQuoteOf(num[0][7:8])
	if diff || start != 6 || end != 6 || text != "    console.log(msg, bye(name));" {
		t.Errorf("added line: %q L%d-%d diff=%v", text, start, end, diff)
	}
	// the second hunk is numbered from its own header
	text, start, end, diff = dqQuoteOf(num[1][:3]) // the diff's last newline leaves a blank row after them
	if diff || start != 20 || end != 22 || text != "a\nb\nc" {
		t.Errorf("second hunk: %q L%d-%d diff=%v", text, start, end, diff)
	}
	// a removed line alone stands where the new file goes on
	if _, start, end, _ = dqQuoteOf(num[0][0:1]); start != 1 || end != 1 {
		t.Errorf("first removed line at L%d-%d", start, end)
	}
}
