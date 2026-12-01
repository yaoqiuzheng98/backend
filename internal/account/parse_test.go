package account

import "testing"

func TestParseFans(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"857", 857},
		{"1,234", 1234},
		{"2.5w", 25000},
		{" 2.5W ", 25000},
		{"1.2万", 12000},
		{"3K", 3000},
		{"", 0},
		{"abc", 0},
		{"0", 0},
	}

	for _, tc := range cases {
		if got := ParseFans(tc.in); got != tc.want {
			t.Errorf("ParseFans(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
