package app

// Chromium's double-click words, per rune of each line, measured in
// Playwright's Chromium on macOS (Linux the same) and Windows
// (x3-out/wordsel/probe.cjs).
var x3ChromiumWords = []struct {
	line     string
	mac, win []string
}{
	{"cat README.md && ls ./src/foo_bar.go",
		[]string{"cat", "cat", "cat", " ", "README", "README", "README", "README", "README", "README", ".", "md", "md", " ", "&", "&", " ", "ls", "ls", " ", ".", "/", "src", "src", "src", "/", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", ".", "go", "go"},
		[]string{"cat ", "cat ", "cat ", " ", "README", "README", "README", "README", "README", "README", ".", "md ", "md ", " ", "&", "& ", " ", "ls ", "ls ", " ", ".", "/", "src", "src", "src", "/", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", "foo_bar", ".", "go", "go"}},
	{"http://example.com/a?b=c#d x@y.io",
		[]string{"http", "http", "http", "http", ":", "/", "/", "example", "example", "example", "example", "example", "example", "example", ".", "com", "com", "com", "/", "a", "?", "b", "=", "c", "#", "d", " ", "x", "@", "y", ".", "io", "io"},
		[]string{"http", "http", "http", "http", ":", "/", "/", "example", "example", "example", "example", "example", "example", "example", ".", "com", "com", "com", "/", "a", "?", "b", "=", "c", "#", "d ", " ", "x", "@", "y", ".", "io", "io"}},
	{"v1.2.3 3.14 1,000 foo-bar a:b a::b",
		[]string{"v1.2.3", "v1.2.3", "v1.2.3", "v1.2.3", "v1.2.3", "v1.2.3", " ", "3.14", "3.14", "3.14", "3.14", " ", "1,000", "1,000", "1,000", "1,000", "1,000", " ", "foo", "foo", "foo", "-", "bar", "bar", "bar", " ", "a", ":", "b", " ", "a", ":", ":", "b"},
		[]string{"v1.2.3 ", "v1.2.3 ", "v1.2.3 ", "v1.2.3 ", "v1.2.3 ", "v1.2.3 ", " ", "3.14 ", "3.14 ", "3.14 ", "3.14 ", " ", "1,000 ", "1,000 ", "1,000 ", "1,000 ", "1,000 ", " ", "foo", "foo", "foo", "-", "bar ", "bar ", "bar ", " ", "a", ":", "b ", " ", "a", ":", ":", "b"}},
	{"it's don't 'q' \"dq\" (p) [s] {c} `t`",
		[]string{"it's", "it's", "it's", "it's", " ", "don't", "don't", "don't", "don't", "don't", " ", "'", "q", "'", " ", "\"", "dq", "dq", "\"", " ", "(", "p", ")", " ", "[", "s", "]", " ", "{", "c", "}", " ", "`", "t", "`"},
		[]string{"it's ", "it's ", "it's ", "it's ", " ", "don't ", "don't ", "don't ", "don't ", "don't ", " ", "'", "q", "' ", " ", "\"", "dq", "dq", "\" ", " ", "(", "p", ") ", " ", "[", "s", "] ", " ", "{", "c", "} ", " ", "`", "t", "`"}},
	{"path/to/file.txt:12:5 ~/x/.env $HOME",
		[]string{"path", "path", "path", "path", "/", "to", "to", "/", "file", "file", "file", "file", ".", "txt", "txt", "txt", ":", "12", "12", ":", "5", " ", "~", "/", "x", "/", ".", "env", "env", "env", " ", "$", "HOME", "HOME", "HOME", "HOME"},
		[]string{"path", "path", "path", "path", "/", "to", "to", "/", "file", "file", "file", "file", ".", "txt", "txt", "txt", ":", "12", "12", ":", "5 ", " ", "~", "/", "x", "/", ".", "env ", "env ", "env ", " ", "$", "HOME", "HOME", "HOME", "HOME"}},
	{"日本語のテキスト 中文字符 한국어",
		[]string{"日本語", "日本語", "日本語", "の", "テキスト", "テキスト", "テキスト", "テキスト", " ", "中文", "中文", "字符", "字符", " ", "한국어", "한국어", "한국어"},
		[]string{"日本語", "日本語", "日本語", "の", "テキスト ", "テキスト ", "テキスト ", "テキスト ", " ", "中文", "中文", "字符 ", "字符 ", " ", "한국어", "한국어", "한국어"}},
	{"a.b. .a end. x..y __init__ a_b-c",
		[]string{"a", ".", "b", ".", " ", ".", "a", " ", "end", "end", "end", ".", " ", "x", ".", ".", "y", " ", "__init__", "__init__", "__init__", "__init__", "__init__", "__init__", "__init__", "__init__", " ", "a_b", "a_b", "a_b", "-", "c"},
		[]string{"a", ".", "b", ". ", " ", ".", "a ", " ", "end", "end", "end", ". ", " ", "x", ".", ".", "y ", " ", "__init__ ", "__init__ ", "__init__ ", "__init__ ", "__init__ ", "__init__ ", "__init__ ", "__init__ ", " ", "a_b", "a_b", "a_b", "-", "c"}},
	{"   spaced   out   ",
		[]string{"   ", "   ", "   ", "spaced", "spaced", "spaced", "spaced", "spaced", "spaced", "   ", "   ", "   ", "out", "out", "out", "   ", "   ", "   "},
		[]string{"   ", "   ", "   ", "spaced   ", "spaced   ", "spaced   ", "spaced   ", "spaced   ", "spaced   ", "   ", "   ", "   ", "out   ", "out   ", "out   ", "   ", "   ", "   "}},
	{"+++ --- *** === >>> ||| ;;",
		[]string{"+", "+", "+", " ", "-", "-", "-", " ", "*", "*", "*", " ", "=", "=", "=", " ", ">", ">", ">", " ", "|", "|", "|", " ", ";", ";"},
		[]string{"+", "+", "+ ", " ", "-", "-", "- ", " ", "*", "*", "* ", " ", "=", "=", "= ", " ", ">", ">", "> ", " ", "|", "|", "| ", " ", ";", ";"}},
	{"café naïve émoji🙂ok tab\there",
		[]string{"café", "café", "café", "café", " ", "naïve", "naïve", "naïve", "naïve", "naïve", " ", "émoji", "émoji", "émoji", "émoji", "émoji", "émoji🙂", "ok", "ok", " ", "tab", "tab", "tab", "\t", "here", "here", "here", "here"},
		[]string{"café ", "café ", "café ", "café ", " ", "naïve ", "naïve ", "naïve ", "naïve ", "naïve ", " ", "émoji", "émoji", "émoji", "émoji", "émoji", "émoji🙂", "ok ", "ok ", " ", "tab\t", "tab\t", "tab\t", "\t", "here", "here", "here", "here"}},
}
