package flare

import (
	"errors"
	"fmt"
	"io/fs"
	"reflect"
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

			if got := inspectError(tt.err).class; got != tt.want {
				t.Errorf("errorClass = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestErrorChain(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("reading: %w", &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist})

	want := []string{"*fmt.wrapError", "*fs.PathError", "*errors.errorString"}
	if got := inspectError(err).chain; !slices.Equal(got, want) {
		t.Errorf("errorChain = %v, want %v", got, want)
	}
}

type selfWrapped struct{}

func (selfWrapped) Error() string { return "loop" }

func (e selfWrapped) Unwrap() error { return e }

func TestErrorChain_stopsOnACycle(t *testing.T) {
	t.Parallel()

	if got := len(inspectError(selfWrapped{}).chain); got != maxErrorChain {
		t.Errorf("errorChain has %d entries, want %d", got, maxErrorChain)
	}
	if got := inspectError(selfWrapped{}).class; got != "flare.selfWrapped" {
		t.Errorf("errorClass = %q", got)
	}
}

type declinedError struct {
	Code string
	Err  error
}

func (e *declinedError) Error() string { return "card declined (" + e.Code + "): " + e.Err.Error() }

func (e *declinedError) Unwrap() error { return e.Err }

func TestPreviousErrors(t *testing.T) {
	t.Parallel()

	declined := &declinedError{Code: "insufficient_funds", Err: errors.New("the issuer declined the charge")}
	pathErr := &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist}

	tests := []struct {
		name string
		err  error
		want []previousError
	}{
		{"wraps nothing", errors.New("boom"), nil},
		{"typed error that wraps nothing", &declinedError{Code: "expired"}, nil},
		{
			"typed error under a fmt.Errorf layer",
			fmt.Errorf("checkout order %d: %w", 12, declined),
			[]previousError{
				{ExceptionClass: "error", Message: "the issuer declined the charge", Stacktrace: []frame{}},
			},
		},
		{
			"typed error under a fmt.Errorf layer under a typed error",
			&declinedError{Code: "io", Err: fmt.Errorf("reading card: %w", pathErr)},
			[]previousError{
				{ExceptionClass: "error", Message: "reading card: open x: file does not exist", Stacktrace: []frame{}},
				{ExceptionClass: "*fs.PathError", Message: "open x: file does not exist", Stacktrace: []frame{}},
				{ExceptionClass: "error", Message: "file does not exist", Stacktrace: []frame{}},
			},
		},
		{
			"only generic errors",
			fmt.Errorf("a: %w", fmt.Errorf("b: %w", errors.New("boom"))),
			[]previousError{
				{ExceptionClass: "error", Message: "b: boom", Stacktrace: []frame{}},
				{ExceptionClass: "error", Message: "boom", Stacktrace: []frame{}},
			},
		},
		{"joined", errors.Join(pathErr, errors.New("boom")), nil},
		{
			"wrapped error with Error and Unwrap methods that panic",
			&fs.PathError{Op: "open", Path: "x", Err: (*declinedError)(nil)},
			[]previousError{
				{ExceptionClass: "*flare.declinedError", Message: "<nil>", Stacktrace: []frame{}},
			},
		},
		{
			"joined under a fmt.Errorf layer",
			fmt.Errorf("saving: %w", errors.Join(pathErr, errors.New("boom"))),
			[]previousError{
				{ExceptionClass: "error", Message: "open x: file does not exist\nboom", Stacktrace: []frame{}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := inspectError(tt.err).previous; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("previousErrors = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestPreviousErrors_stopsOnACycle(t *testing.T) {
	t.Parallel()

	previous := inspectError(selfWrapped{}).previous
	if len(previous) != maxPreviousErrors {
		t.Fatalf("previousErrors has %d entries, want %d", len(previous), maxPreviousErrors)
	}
	if previous[0].ExceptionClass != "flare.selfWrapped" || previous[0].Message != "loop" {
		t.Errorf("previousErrors[0] = %#v", previous[0])
	}
}
