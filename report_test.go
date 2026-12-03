package flare

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing"
)

func TestErrorClass(t *testing.T) {
	t.Parallel()

	pathErr := &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist}

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"plain error", errors.New("boom"), "error"},
		{"typed error", pathErr, "*fs.PathError"},
		{"wrapped once", fmt.Errorf("reading: %w", pathErr), "*fs.PathError"},
		{"wrapped twice", fmt.Errorf("a: %w", fmt.Errorf("b: %w", pathErr)), "*fs.PathError"},
		{"joined", errors.Join(pathErr, errors.New("boom")), "error"},
		{"wrapped plain error", fmt.Errorf("a: %w", errors.New("boom")), "error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := errorClass(tt.err); got != tt.want {
				t.Errorf("errorClass = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorChain(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("reading: %w", &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist})

	want := []string{"*fmt.wrapError", "*fs.PathError", "*errors.errorString"}
	if got := errorChain(err); !slices.Equal(got, want) {
		t.Errorf("errorChain = %v, want %v", got, want)
	}
}

type selfWrapped struct{}

func (selfWrapped) Error() string { return "loop" }

func (e selfWrapped) Unwrap() error { return e }

func TestErrorChain_stopsOnACycle(t *testing.T) {
	t.Parallel()

	if got := len(errorChain(selfWrapped{})); got != maxErrorChain {
		t.Errorf("errorChain has %d entries, want %d", got, maxErrorChain)
	}
	if got := errorClass(selfWrapped{}); got != "flare.selfWrapped" {
		t.Errorf("errorClass = %q", got)
	}
}
