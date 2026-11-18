package threadshttp

import "testing"

// The title prompt names the user's language when the script tells it,
// as electron/title-language.test.ts. (Discord: Lifesign)
func TestTitleLanguage(t *testing.T) {
	for _, c := range []struct {
		texts []string
		want  string
	}{
		{[]string{"帮我看看这个函数为什么返回空数组"}, "Chinese"},
		{[]string{"這個函數為什麼回傳空陣列"}, "Chinese"},
		{[]string{"この関数が空の配列を返す理由を教えて"}, "Japanese"},
		{[]string{"カレーのレシピ"}, "Japanese"},
		{[]string{"이 함수가 빈 배열을 반환하는 이유"}, "Korean"},
		{[]string{"用 React 写一个 useDebounce hook，参数是 delay", "再加上 TypeScript 类型"}, "Chinese"},
		{[]string{"这个日文词「の」是什么意思，在句子里怎么用，举几个例子说明一下"}, "Chinese"},
		{[]string{"fix the sidebar flicker"}, ""},
		{[]string{"what does 猫 mean"}, ""},
		{nil, ""},
	} {
		if got := titleLanguage(c.texts); got != c.want {
			t.Errorf("titleLanguage(%q) = %q, want %q", c.texts, got, c.want)
		}
	}
	if got := titleLanguageHint([]string{"你好，今天天气怎么样"}); got != "\n\nThe user writes in Chinese: write the title in Chinese." {
		t.Errorf("hint %q", got)
	}
	if got := titleLanguageHint([]string{"hello"}); got != "" {
		t.Errorf("hint for English %q", got)
	}
}
