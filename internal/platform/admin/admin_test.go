package admin

import "testing"

func TestSafeNext(t *testing.T) {
	if got := safeNext("/admin/collectors?x=1"); got != "/admin/collectors?x=1" {
		t.Fatalf("safeNext = %q", got)
	}
	for _, value := range []string{"https://evil.example", "//evil.example", "/other"} {
		if got := safeNext(value); got != "/admin/collectors" {
			t.Fatalf("safeNext(%q) = %q", value, got)
		}
	}
}

func TestParseIntList(t *testing.T) {
	got := parseIntList("1, 2,2, x")
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 2 {
		t.Fatalf("parseIntList = %v", got)
	}
	if got := parseIntList(""); len(got) != 3 {
		t.Fatalf("default task types = %v", got)
	}
}
