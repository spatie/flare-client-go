package scope

import (
	"context"
	"maps"
	"testing"
)

func TestAttributes(t *testing.T) {
	t.Parallel()

	if got := Attributes(context.Background()); got != nil {
		t.Errorf("empty context: got %v, want nil", got)
	}

	route := ""
	parent := With(context.Background(), func() map[string]any {
		return map[string]any{"http.route": route, "user.id": "1"}
	})
	child := With(parent, func() map[string]any { return map[string]any{"user.id": "2"} })
	route = "/users/{id}"

	if got, want := Attributes(parent), (map[string]any{"http.route": "/users/{id}", "user.id": "1"}); !maps.Equal(got, want) {
		t.Errorf("parent: got %v, want %v", got, want)
	}
	if got, want := Attributes(child), (map[string]any{"http.route": "/users/{id}", "user.id": "2"}); !maps.Equal(got, want) {
		t.Errorf("child: got %v, want %v", got, want)
	}
}
