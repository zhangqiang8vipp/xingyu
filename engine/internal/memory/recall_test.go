package memory

import (
	"strings"
	"testing"
)

func TestRecallPatterns(t *testing.T) {
	got := recallPatterns("xingyu 部署 端口")
	if len(got) != 3 || got[0] != "%xingyu%" || got[1] != "%部署%" || got[2] != "%端口%" {
		t.Fatalf("unexpected token patterns: %v", got)
	}
	long := strings.Join(recallPatterns("部署端口配置"), ",")
	for _, want := range []string{"%部署端口配置%", "%部署%", "%端口%", "%配置%"} {
		if !strings.Contains(long, want) {
			t.Fatalf("long CJK query should include %q, got %s", want, long)
		}
	}
	if len(recallPatterns("   ")) != 0 {
		t.Fatal("blank query should produce no patterns")
	}
}
