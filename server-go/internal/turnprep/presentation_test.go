package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// electron/presentation-routing.test.ts's cases.
func TestShouldEnablePresentationSkill(t *testing.T) {
	for _, s := range []string{
		"帮我生成一份 PPT",
		"Create a presentation for the board",
		"Please redesign this slide deck",
		"根据这些数据制作路演材料",
		"优化 quarterly-review.pptx",
		"给孩子做个数学课件",
	} {
		if !ShouldEnablePresentationSkill(s, nil) {
			t.Errorf("%q: want routed", s)
		}
	}
	for _, s := range []string{"修复网页里的 slider", "写一份季度报告", "总结这篇文章", "make the sidebar narrower"} {
		if ShouldEnablePresentationSkill(s, nil) {
			t.Errorf("%q: want not routed", s)
		}
	}
	part, err := jsonx.Parse([]byte(`[{"type":"file","filename":"board-review.pptx","mediaType":"application/vnd.openxmlformats-officedocument.presentationml.presentation"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if !ShouldEnablePresentationSkill("", part) {
		t.Error("a file-only PPTX attachment: want routed")
	}
	// A matching key's string is judged as is; another key's string too.
	other, _ := jsonx.Parse([]byte(`[{"type":"file","url":"data:application/vnd.ms-powerpoint;base64,AA"}]`))
	if !ShouldEnablePresentationSkill("", other) {
		t.Error("a PowerPoint data URL: want routed")
	}
	deep, _ := jsonx.Parse([]byte(`[[[[[[{"filename":"x.pptx"}]]]]]]`))
	if ShouldEnablePresentationSkill("", deep) {
		t.Error("deeper than 5: want not routed")
	}
	if ShouldEnablePresentationSkill("", jsonx.Raw(`[{"filename":"notes.txt"}]`)) {
		t.Error("a text file: want not routed")
	}
}
