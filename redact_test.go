package flare

import "testing"

func TestRedactURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		url  string
		want string
	}{
		{"nothing to redact", "https://shop.test/users/7?tab=orders", "https://shop.test/users/7?tab=orders"},
		{"user name and password", "https://me:secret@shop.test/a", "https://REDACTED:REDACTED@shop.test/a"},
		{"user name only", "https://me@shop.test", "https://REDACTED@shop.test"},
		{"signed parameter", "https://shop.test/a?X-Amz-Signature=abc&page=2", "https://shop.test/a?X-Amz-Signature=REDACTED&page=2"},
		{"letter case of the key", "https://shop.test/a?SIGNATURE=abc&page=2", "https://shop.test/a?SIGNATURE=REDACTED&page=2"},
		{"fragment", "https://shop.test/a?sig=abc#top", "https://shop.test/a?sig=REDACTED#top"},
		{"other parameters stay", "https://shop.test/a?design=abc", "https://shop.test/a?design=abc"},
		{"path only", "/a?sig=abc", "/a?sig=REDACTED"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := RedactURL(tt.url); got != tt.want {
				t.Errorf("RedactURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}
