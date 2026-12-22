package doc

import "testing"

func TestExtractOutlineCountsRunes(t *testing.T) {
	out := ExtractOutline("# 标题\n中文内容")
	if len(out) != 1 || out[0].Chars != 9 {
		t.Fatalf("outline Chars must count runes not bytes: %+v", out)
	}
}
