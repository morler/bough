package codemode

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-quickjs/go-quickjs"
)

var nativeFrame = regexp.MustCompile(" at github\\.com/andreylukin/bough/\\S+ \\(native\\)")

var nodeGlobals = map[string]string{
	"require": "there are no modules here — use tools.bash, tools.view, tools.write, tools.patch",
	"Buffer":  "no Buffer — tools.bash returns a string, and tools.write takes one",
	"process": "no process — the shell is tools.bash(\"…\")",
	"fetch":   "no fetch — run curl through tools.bash",
	"fs":      "no fs — read with tools.view, write with tools.write",
	"module":  "there are no modules here — everything is tools.*",
}

func nodeHint(msg string) string {
	name, _, ok := strings.Cut(msg, " is not defined")
	if !ok {
		return ""
	}
	if hint, node := nodeGlobals[strings.TrimSpace(strings.TrimPrefix(name, "ReferenceError:"))]; node {
		return " — this is not Node: " + hint
	}
	return ""
}

func cleanErr(err error) error {
	if err == nil {
		return nil
	}
	msg := nativeFrame.ReplaceAllString(err.Error(), "")
	// goja labelled an error returned by a Go tool as GoError. The UI
	// removes that wrapper before formatting bash failures; a JavaScript
	// Error must keep its ordinary Error prefix instead. QuickJS retains
	// the original Go error as the exception's unwrap cause, which lets us
	// make the same distinction without guessing from the message text.
	var jsErr *quickjs.Error
	if errors.As(err, &jsErr) && jsErr.Unwrap() != nil {
		msg = "GoError: " + strings.TrimPrefix(msg, "Error: ")
	}
	msg += nodeHint(msg)
	if msg != err.Error() {
		return errors.New(msg)
	}
	return err
}

var (
	quickjsLineColumn   = regexp.MustCompile("\\(line ([0-9]+), column ([0-9]+)\\)")
	quickjsFilePosition = regexp.MustCompile("\\([^()\\n]*:([0-9]+):([0-9]+)\\)")
	toolCallPattern     = regexp.MustCompile("tools\\.([A-Za-z_$][A-Za-z0-9_$]*)")
)

func sourcePosition(err error) (line, column int, ok bool) {
	var syntax *quickjs.SyntaxError
	if errors.As(err, &syntax) {
		_, line, column = syntax.Position()
		if line > 0 {
			return line, column, true
		}
	}
	msg := err.Error()
	if !strings.Contains(msg, "SyntaxError") {
		return 0, 0, false
	}
	for _, pattern := range []*regexp.Regexp{quickjsLineColumn, quickjsFilePosition} {
		if match := pattern.FindStringSubmatch(msg); len(match) == 3 {
			line, _ = strconv.Atoi(match[1])
			column, _ = strconv.Atoi(match[2])
			return line, column, true
		}
	}
	return 0, 0, false
}

func withSource(code string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if strings.Contains(msg, "undefined is not a function") {
		matches := toolCallPattern.FindAllStringSubmatch(code, -1)
		if len(matches) > 0 {
			msg = "TypeError: tools." + matches[len(matches)-1][1] + " is not a function"
		}
	}
	line, column, ok := sourcePosition(err)
	if !ok {
		if msg != err.Error() {
			return errors.New(msg)
		}
		return cleanErr(err)
	}
	lines := strings.Split(code, "\n")
	if line < 1 || line > len(lines) {
		return cleanErr(err)
	}
	msg = strings.Replace(msg, "quickjs: SyntaxError: ", "SyntaxError: ", 1)
	src := lines[line-1]
	if len(src) > 200 {
		lo := max(0, column-100)
		hi := min(len(src), lo+200)
		src, column = "…"+src[lo:hi], column-lo+1
	}
	caret := strings.Repeat(" ", max(column-1, 0)) + "^"
	return fmt.Errorf("%s\n  %s\n  %s", msg, src, caret)
}

func displayValue(v Value) string {
	if v.isZero() {
		return "undefined"
	}
	raw := v.raw()
	if raw.IsUndefined() || raw.IsNull() {
		return raw.String()
	}
	if raw.Kind() == quickjs.KindSymbol {
		var description string
		if err := raw.Decode(&description); err == nil {
			return description
		}
	}
	if raw.Kind() == quickjs.KindObject {
		if bytes, ok := raw.Bytes(); ok {
			return string(bytes)
		}
	}

	text := raw.String()
	switch raw.Kind() {
	case quickjs.KindArray:
		// Arrays use the JSON representation below.
	case quickjs.KindObject:
		if text == "[object Promise]" || text == "[object Map]" || text == "[object Set]" || text == "[object WeakMap]" || text == "[object WeakSet]" {
			return text
		}
		if text != "[object Object]" && len(raw.Keys()) == 0 {
			return text
		}
	case quickjs.KindFunction, quickjs.KindBigInt, quickjs.KindSymbol:
		return text
	default:
		return text
	}

	var exported any
	if err := raw.Decode(&exported); err != nil {
		return text
	}
	encoded, err := json.MarshalIndent(normalizeExport(exported), "", "  ")
	if err != nil {
		return text
	}
	return string(encoded)
}

func exportValue(v Value) any { return normalizeExport(v.Export()) }

func exportRaw(vm *VM, raw quickjs.Value) any { return exportValue(vm.wrapValue(raw)) }

func normalizeExport(v any) any {
	switch x := v.(type) {
	case quickjs.Value:
		if x.IsFunction() || x.IsUndefined() || x.IsNull() {
			return nil
		}
		var natural any
		if err := x.Decode(&natural); err == nil {
			return normalizeExport(natural)
		}
		return x.String()
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && math.Trunc(x) == x && x >= -9223372036854775808.0 && x < 9223372036854775808.0 {
			return int64(x)
		}
		return x
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = normalizeExport(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for key, item := range x {
			out[key] = normalizeExport(item)
		}
		return out
	default:
		return v
	}
}

func isPromise(v Value) bool {
	return !v.isZero() && v.raw().Kind() == quickjs.KindObject && v.raw().String() == "[object Promise]"
}
