package collector

import "testing"

func TestSignQueryMatchesFrontend(t *testing.T) {
	token := "test-token"
	got := signQuery(token, 1796132112, []queryPair{{Key: "source", Value: "detail"}})
	want := "9b391e88898fe755833b6e4559ec5548"
	if got != want {
		t.Fatalf("sign = %s, want %s", got, want)
	}
}

func TestBuildSignedURLAt(t *testing.T) {
	url := buildSignedURLAt(
		"https://api.example.com/v3/",
		"/tasks",
		[]queryPair{
			{Key: "size", Value: "20"},
			{Key: "task_types", Value: "1"},
			{Key: "task_types", Value: "2"},
		},
		"token",
		123,
	)
	wantPrefix := "https://api.example.com/v3/tasks?size=20&task_types=1&task_types=2&t=123&sign="
	if len(url) <= len(wantPrefix) || url[:len(wantPrefix)] != wantPrefix {
		t.Fatalf("url = %s, want prefix %s", url, wantPrefix)
	}
}
