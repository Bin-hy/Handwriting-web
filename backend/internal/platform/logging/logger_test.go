package logging

import "testing"

func TestRedactKey(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"HW-7K2M-9F3A-2B4C-1D5E", "HW-****-****-****-1D5E"},
		{"key=hw-7k2m-9f3a-2b4c-1d5e", "key=hw-****-****-****-1d5e"},
		{"ordinary text 1234-5678", "ordinary text 1234-5678"},
		{"HW-7K2M-9F3A-2B4C", "HW-7K2M-9F3A-2B4C"},
	}
	for _, tc := range cases {
		if got := RedactKey(tc.in); got != tc.want {
			t.Fatalf("RedactKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
