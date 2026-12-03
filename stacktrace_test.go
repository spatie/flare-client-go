package flare

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSnippet_MarshalJSON(t *testing.T) {
	t.Parallel()

	got, err := json.Marshal(snippet{first: 9, lines: []string{"a", `b "quoted"`, "c"}})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	want := `{"9":"a","10":"b \"quoted\"","11":"c"}`
	if string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestTrimPanic(t *testing.T) {
	t.Parallel()

	names := func(frames []runtime.Frame) string {
		var out []string
		for _, f := range frames {
			out = append(out, f.Function)
		}

		return strings.Join(out, " ")
	}
	stack := func(functions ...string) []runtime.Frame {
		var frames []runtime.Frame
		for _, fn := range functions {
			frames = append(frames, runtime.Frame{Function: fn})
		}

		return frames
	}

	tests := []struct {
		name  string
		stack []runtime.Frame
		want  string
	}{
		{
			name:  "explicit panic",
			stack: stack("flare.Recover", "runtime.gopanic", "app.Handle", "main.main"),
			want:  "app.Handle main.main",
		},
		{
			name:  "runtime error",
			stack: stack("flare.Recover", "runtime.gopanic", "runtime.panicmem", "runtime.sigpanic", "app.Handle"),
			want:  "app.Handle",
		},
		{
			name:  "no panic on the stack",
			stack: stack("app.Handle", "main.main"),
			want:  "app.Handle main.main",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := names(trimPanic(tt.stack)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSplitFunction(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		wantPkg      string
		wantFunction string
	}{
		{"main.main", "main", "main"},
		{"main.main.func1", "main", "main.func1"},
		{"app/handlers.Show", "app/handlers", "Show"},
		{"github.com/acme/shop/users.(*Store).Find", "github.com/acme/shop/users", "(*Store).Find"},
		{"net/http.HandlerFunc.ServeHTTP", "net/http", "HandlerFunc.ServeHTTP"},
		{"", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pkg, function := splitFunction(tt.name)
			if pkg != tt.wantPkg || function != tt.wantFunction {
				t.Errorf("got (%q, %q), want (%q, %q)", pkg, function, tt.wantPkg, tt.wantFunction)
			}
		})
	}
}

func TestClient_isApplication(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		modules []string
		pkg     string
		file    string
		want    bool
	}{
		{"main package", []string{"app"}, "main", "/src/main.go", true},
		{"main module", []string{"app"}, "app", "/src/app.go", true},
		{"package in main module", []string{"app"}, "app/handlers", "/src/handlers/show.go", true},
		{"module with the same prefix", []string{"app"}, "application/x", "/src/x.go", false},
		{"standard library", []string{"app"}, "net/http", "/go/src/net/http/server.go", false},
		{"dependency", []string{"app"}, "github.com/acme/lib", "/go/pkg/mod/github.com/acme/lib@v1.0.0/lib.go", false},
		{"unknown main module, own code", nil, "github.com/acme/shop", "/src/shop.go", true},
		{"unknown main module, dependency", nil, "github.com/acme/lib", "/go/pkg/mod/github.com/acme/lib@v1.0.0/lib.go", false},
		{"unknown main module, standard library", nil, "net/http", "/go/src/net/http/server.go", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &Client{cfg: config{appModules: tt.modules}}
			if got := client.isApplication(tt.pkg, tt.file); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReadSnippet(t *testing.T) {
	t.Parallel()

	var source strings.Builder
	for range 40 {
		source.WriteString("line\n")
	}
	file := filepath.Join(t.TempDir(), "source.go")
	if err := os.WriteFile(file, []byte(source.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		file      string
		line      int
		wantFirst int
		wantLines int
	}{
		{"middle of the file", file, 20, 5, 31},
		{"start of the file", file, 1, 1, 16},
		{"end of the file", file, 40, 25, 16},
		{"line past the end", file, 100, 0, 0},
		{"missing file", filepath.Join(t.TempDir(), "missing.go"), 3, 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := readSnippet(tt.file, tt.line)
			if tt.wantLines == 0 {
				if got != nil {
					t.Fatalf("got %d lines, want no snippet", len(got.lines))
				}

				return
			}
			if got == nil {
				t.Fatal("got no snippet")
			}
			if got.first != tt.wantFirst || len(got.lines) != tt.wantLines {
				t.Errorf("got first %d with %d lines, want first %d with %d lines",
					got.first, len(got.lines), tt.wantFirst, tt.wantLines)
			}
		})
	}
}

func TestParseStack(t *testing.T) {
	t.Parallel()

	stack := "goroutine 7 [running]:\n" +
		"app/handlers.(*Users).Show(0x14000112000, {0x1, 0x2})\n" +
		"\t/src/handlers/users.go:42 +0x1c\n" +
		"main.main.func1()\n" +
		"\t/src/main.go:8\n" +
		"created by net/http.(*Server).Serve in goroutine 1\n" +
		"\t/go/src/net/http/server.go:3454 +0x3d8\n"

	want := []runtime.Frame{
		{Function: "app/handlers.(*Users).Show", File: "/src/handlers/users.go", Line: 42},
		{Function: "main.main.func1", File: "/src/main.go", Line: 8},
		{Function: "net/http.(*Server).Serve", File: "/go/src/net/http/server.go", Line: 3454},
	}

	got := parseStack([]byte(stack))
	if len(got) != len(want) {
		t.Fatalf("got %d frames, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Function != want[i].Function || got[i].File != want[i].File || got[i].Line != want[i].Line {
			t.Errorf("frame %d = %s %s:%d, want %s %s:%d", i,
				got[i].Function, got[i].File, got[i].Line, want[i].Function, want[i].File, want[i].Line)
		}
	}

	if frames := parseStack(nil); frames != nil {
		t.Errorf("empty stack: got %v, want no frames", frames)
	}
}

func TestReadSnippet_onlyReadsGoSourceFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	secret := filepath.Join(dir, "secret.env")
	folder := filepath.Join(dir, "folder.go")
	for _, file := range []string{source, secret} {
		if err := os.WriteFile(file, []byte("package main\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	if readSnippet(source, 1) == nil {
		t.Error("a Go file at a full path was not read")
	}
	for name, file := range map[string]string{
		"not a Go file":   secret,
		"not a file":      folder,
		"a relative path": "stacktrace.go",
	} {
		if readSnippet(file, 1) != nil {
			t.Errorf("%s was read: %s", name, file)
		}
	}
}

func TestSkipFrames(t *testing.T) {
	t.Parallel()

	names := func(frames []runtime.Frame) []string {
		var out []string
		for _, f := range frames {
			out = append(out, f.Function)
		}

		return out
	}
	stack := func(functions ...string) []runtime.Frame {
		var out []runtime.Frame
		for _, function := range functions {
			out = append(out, runtime.Frame{Function: function})
		}

		return out
	}

	tests := []struct {
		name   string
		frames []runtime.Frame
		want   []string
	}{
		{
			"drops the hook and the framework",
			stack("example.com/sdk.(*Package).report", "go.laravel.com/web.(*Kernel).report", "main.show", "go.laravel.com/web.serve"),
			[]string{"main.show", "go.laravel.com/web.serve"},
		},
		{
			"drops the standard library between skipped frames",
			stack("go.laravel.com.call", "slices.Backward", "go.laravel.com.hooks", "net/http.serve"),
			[]string{"net/http.serve"},
		},
		{
			"keeps the stack when nothing would be left",
			stack("go.laravel.com.call"),
			[]string{"go.laravel.com.call"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := names(skipFrames(tt.frames, []string{"example.com/sdk.(*Package).report", "go.laravel.com"}))
			if !slices.Equal(got, tt.want) {
				t.Errorf("skipFrames = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUnescape(t *testing.T) {
	t.Parallel()

	if got := unescape("go%2elaravel%2ecom.(*Registrar).errors"); got != "go.laravel.com.(*Registrar).errors" {
		t.Errorf("unescape = %q", got)
	}
	if got := unescape("main.run"); got != "main.run" {
		t.Errorf("unescape = %q", got)
	}
}
