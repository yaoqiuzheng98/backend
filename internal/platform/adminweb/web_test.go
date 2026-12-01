package adminweb

import "testing"

func TestBuild(t *testing.T) {
	if _, err := Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
}
