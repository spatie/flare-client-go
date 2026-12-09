package flare

import (
	"net/http"
	"testing"
)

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
		{"sensitive parameter", "https://shop.test/a?token=abc&page=2", "https://shop.test/a?token=REDACTED&page=2"},
		{"letter case of a sensitive key", "/a?Token=abc&SECRET=def&key=ghi", "/a?Token=REDACTED&SECRET=REDACTED&key=REDACTED"},
		{"other default keys", "/a?api_key=abc&access_token=def", "/a?api_key=REDACTED&access_token=REDACTED"},
		{"sensitive word in a longer key", "/a?keyword=abc&client_secret=def", "/a?keyword=abc&client_secret=def"},
		{"password", "/login?user=me&password=abc", "/login?user=me&password=REDACTED"},
		{"encoded key", "/a?to%6Ben=abc", "/a?to%6Ben=REDACTED"},
		{"key without a value", "/a?token&page=2", "/a?token&page=2"},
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

func TestClient_RedactURL(t *testing.T) {
	t.Parallel()

	t.Run("uses the default names", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t, http.StatusCreated)
		if got, want := client.RedactURL("/a?token=abc&pin=1234"), "/a?token=REDACTED&pin=1234"; got != want {
			t.Errorf("RedactURL = %q, want %q", got, want)
		}
	})

	t.Run("adds the names of the option to the default names", func(t *testing.T) {
		t.Parallel()

		client, _ := newTestClient(t, http.StatusCreated, WithCensoredQueryParameters("PIN"), WithCensoredQueryParameters("code"))
		if got, want := client.RedactURL("/a?token=abc&pin=1234&code=x"), "/a?token=REDACTED&pin=REDACTED&code=REDACTED"; got != want {
			t.Errorf("RedactURL = %q, want %q", got, want)
		}
	})
}
