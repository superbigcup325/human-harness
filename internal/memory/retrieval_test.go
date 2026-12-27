package memory

import (
	"strings"
	"testing"
)

func TestRetrievalCases(t *testing.T) {
	s, _, r := fixture(t)
	confirm(t, s, r, "add decision 分配查询只访问绑定工作台")
	confirm(t, s, r, "add knowledge API 接口使用版本标签")
	confirm(t, s, r, "add open 是否允许查询所有工作台")
	confirm(t, s, r, "add knowledge 工作台如何绑定")
	cases := []struct{ query, want string }{
		{"工作台", "#1 "}, {"分配 工作台", "#1 "}, {"api", "#2 "}, {"版本标签", "#2 "}, {"接口 api", "#2 "}, {"所有工作台", unavailable}, {"指标", unavailable},
	}
	for _, c := range cases {
		got := ask(t, s, r, "find "+c.query)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: want %s got %s", c.query, c.want, got)
		}
	}
	t.Log("paraphrase probe:", ask(t, s, r, "find 派单走哪个服务"))
}

func TestExpiry(t *testing.T) {
	s, _, r := fixture(t)
	confirm(t, s, r, "add decision until 2001-01-01 legacy rule")
	if got := ask(t, s, r, "find legacy"); got != unavailable {
		t.Fatal(got)
	}
	if got := ask(t, s, r, "show 1"); !strings.Contains(got, "已过期") {
		t.Fatal(got)
	}
	confirm(t, s, r, "edit 1 until 2999-01-01 replacement")
	if got := ask(t, s, r, "find replacement"); !strings.Contains(got, "v2") {
		t.Fatal(got)
	}
}

func TestOpenQuestionPages(t *testing.T) {
	s, _, r := fixture(t)
	confirm(t, s, r, "add open oldest")
	for range pageSize {
		confirm(t, s, r, "add open newer")
	}
	got := ask(t, s, r, "list open")
	if strings.Contains(got, "oldest") || !strings.Contains(got, "/memory list open 2") {
		t.Fatal(got)
	}
	confirm(t, s, r, "add open latest")
	if got := ask(t, s, r, "list open 2"); !strings.Contains(got, "oldest") || strings.Contains(got, "newer") {
		t.Fatal(got)
	}
	if got := ask(t, s, r, "list open -1"); got != usage {
		t.Fatal(got)
	}
}
