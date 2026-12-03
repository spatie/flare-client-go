package flare

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	maxFrames        = 64
	snippetRadius    = 15
	maxSnippetLength = 250
)

type frame struct {
	File               string   `json:"file"`
	LineNumber         int      `json:"lineNumber"`
	Class              string   `json:"class,omitempty"`
	Method             string   `json:"method,omitempty"`
	CodeSnippet        *snippet `json:"codeSnippet,omitempty"`
	IsApplicationFrame bool     `json:"isApplicationFrame"`
}

// snippet holds consecutive source lines, starting at line number first.
type snippet struct {
	first int
	lines []string
}

// MarshalJSON writes the lines as an object keyed by line number, in file
// order. A plain map would sort "10" before "9".
func (s snippet) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, line := range s.lines {
		if i > 0 {
			buf.WriteByte(',')
		}
		text, err := json.Marshal(line)
		if err != nil {
			return nil, err
		}
		buf.WriteString(`"` + strconv.Itoa(s.first+i) + `":`)
		buf.Write(text)
	}
	buf.WriteByte('}')

	return buf.Bytes(), nil
}

// callers returns the program counters of the stack. With skip 0 the first
// one is the function that calls callers.
func callers(skip int) []uintptr {
	pcs := make([]uintptr, maxFrames)

	return pcs[:runtime.Callers(skip+2, pcs)]
}

// resolveFrames turns program counters into frames.
func resolveFrames(pcs []uintptr, panicked bool) []runtime.Frame {
	var frames []runtime.Frame
	if len(pcs) > 0 {
		iter := runtime.CallersFrames(pcs)
		for {
			f, more := iter.Next()
			f.Function = unescape(f.Function)
			frames = append(frames, f)
			if !more {
				break
			}
		}
	}
	if panicked {
		frames = trimPanic(frames)
	}

	return frames
}

// parseStack reads frames from a stack trace in the format of
// runtime/debug.Stack: a function line followed by an indented file line.
func parseStack(stack []byte) []runtime.Frame {
	var frames []runtime.Frame

	lines := strings.Split(string(stack), "\n")
	for i := 0; i+1 < len(lines); i++ {
		location, isLocation := strings.CutPrefix(lines[i+1], "\t")
		if !isLocation || strings.HasPrefix(lines[i], "\t") {
			continue
		}

		function := lines[i]
		if created, ok := strings.CutPrefix(function, "created by "); ok {
			function, _, _ = strings.Cut(created, " in goroutine ")
		} else if paren := strings.LastIndex(function, "("); paren >= 0 {
			function = function[:paren]
		}

		location, _, _ = strings.Cut(location, " +0x")
		file, lineNumber := location, 0
		if colon := strings.LastIndex(location, ":"); colon >= 0 {
			if n, err := strconv.Atoi(location[colon+1:]); err == nil {
				file, lineNumber = location[:colon], n
			}
		}

		frames = append(frames, runtime.Frame{Function: unescape(function), File: file, Line: lineNumber})
		i++
	}

	return frames
}

func (c *Client) stacktrace(raw []runtime.Frame) []frame {
	// Flare rejects a report without frames.
	if len(raw) == 0 {
		return []frame{{File: "unknown"}}
	}

	frames := make([]frame, 0, len(raw))
	for _, f := range raw {
		class, method := splitFunction(f.Function)
		file := f.File
		if file == "" {
			file = "unknown"
		}
		frames = append(frames, frame{
			File:               file,
			LineNumber:         f.Line,
			Class:              class,
			Method:             method,
			CodeSnippet:        readSnippet(f.File, f.Line),
			IsApplicationFrame: c.isApplication(class, f.File),
		})
	}

	return frames
}

// trimPanic drops the frames above the function that panicked: the deferred
// function that recovered, runtime.gopanic, and the runtime's own helpers.
func trimPanic(frames []runtime.Frame) []runtime.Frame {
	for i, f := range frames {
		if f.Function != "runtime.gopanic" {
			continue
		}

		rest := frames[i+1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0].Function, "runtime.") {
			rest = rest[1:]
		}
		if len(rest) > 0 {
			return rest
		}

		break
	}

	return frames
}

// skipFrames drops the leading frames whose function starts with one of
// the prefixes. It keeps the stack as it is when nothing would be left.
func skipFrames(frames []runtime.Frame, prefixes []string) []runtime.Frame {
	if len(prefixes) == 0 {
		return frames
	}

	// Standard library frames between skipped frames go too, such as the
	// iterator a framework uses to call its hooks.
	keep := 0
	for i, f := range frames {
		skipped := slices.ContainsFunc(prefixes, func(prefix string) bool {
			return strings.HasPrefix(f.Function, prefix)
		})
		if skipped {
			keep = i + 1
		} else if !isStandardLibrary(f.Function) {
			break
		}
	}
	if keep == len(frames) {
		return frames
	}

	return frames[keep:]
}

func isStandardLibrary(function string) bool {
	pkg, _ := splitFunction(function)
	first, _, _ := strings.Cut(pkg, "/")

	return pkg != "main" && !strings.Contains(first, ".")
}

// unescape undoes the escaping of dots in function names: the runtime
// writes the package go.laravel.com as "go%2elaravel%2ecom".
func unescape(function string) string {
	if !strings.Contains(function, "%") {
		return function
	}
	if plain, err := url.PathUnescape(function); err == nil {
		return plain
	}

	return function
}

// splitFunction splits a function name from the runtime, such as
// "app/handlers.(*Users).Show", into its package path and the rest.
func splitFunction(name string) (pkg, function string) {
	slash := strings.LastIndex(name, "/")
	dot := strings.Index(name[slash+1:], ".")
	if dot < 0 {
		return "", name
	}
	dot += slash + 1

	return name[:dot], name[dot+1:]
}

func (c *Client) isApplication(pkg, file string) bool {
	if pkg == "main" {
		return true
	}
	// A frame without a function, as an integration can pass: go by the
	// file. Dependencies live in the module cache ("name@version").
	if pkg == "" {
		return file != "" && !strings.Contains(file, "@")
	}

	if len(c.cfg.appModules) > 0 {
		for _, module := range c.cfg.appModules {
			if pkg == module || strings.HasPrefix(pkg, module+"/") {
				return true
			}
		}

		return false
	}

	// The main module is unknown, as in test binaries. Dependencies live in
	// the module cache ("name@version") and the standard library has no
	// domain in its package paths.
	first, _, _ := strings.Cut(pkg, "/")

	return strings.Contains(first, ".") && !strings.Contains(file, "@")
}

// readSnippet reads the source lines around line. It returns nil when the
// source file is not on this machine, which is normal in production.
func readSnippet(file string, line int) *snippet {
	// Only Go source at a full path. Anything else is not ours to send.
	if line < 1 || !filepath.IsAbs(file) || filepath.Ext(file) != ".go" {
		return nil
	}
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return nil
	}

	f, err := os.Open(file) //nolint:gosec // checked above
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	s := &snippet{first: max(1, line-snippetRadius)}
	scanner := bufio.NewScanner(f)
	for n := 1; n <= line+snippetRadius && scanner.Scan(); n++ {
		if n < s.first {
			continue
		}
		text := scanner.Text()
		if runes := []rune(text); len(runes) > maxSnippetLength {
			text = string(runes[:maxSnippetLength])
		}
		s.lines = append(s.lines, text)
	}
	if len(s.lines) == 0 {
		return nil
	}

	return s
}
