package codemode

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/go-quickjs/go-quickjs"
)

var nodeGlobals = map[string]string{
	"require": "there are no modules here — use tools.bash, tools.view, tools.write, tools.patch",
	"Buffer":  "no Buffer — tools.bash returns a string, and tools.write takes one",
	"process": "no process — the shell is tools.bash(\"…\")",
	"fetch":   "no fetch — run curl through tools.bash",
	"fs":      "no fs — read with tools.view, write with tools.write",
	"module":  "there are no modules here — everything is tools.*",
}

func nodeHint(msg string) string {
	name, ok := strings.CutPrefix(msg, "ReferenceError: ")
	if !ok {
		return ""
	}
	name, ok = strings.CutSuffix(name, " is not defined")
	if hint, found := nodeGlobals[name]; ok && found {
		return " — this is not Node: " + hint
	}
	return ""
}

func cleanErr(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	// Keep the Go-tool marker used by the transcript, without applying it
	// to errors that JavaScript created itself.
	var jsErr *quickjs.Error
	if errors.As(err, &jsErr) && jsErr.Unwrap() != nil {
		return errors.New("GoError: " + strings.TrimPrefix(msg, "Error: "))
	}
	if hint := nodeHint(msg); hint != "" {
		return errors.New(msg + hint)
	}
	return err
}

var toolCallPattern = regexp.MustCompile("tools\\.([A-Za-z_$][A-Za-z0-9_$]*)")

func withSource(code string, err error) error {
	var syntax *quickjs.SyntaxError
	if !errors.As(err, &syntax) {
		return err
	}
	_, line, column := syntax.Position()
	msg := strings.TrimPrefix(syntax.Error(), "quickjs: ")
	// JavaScript counts CR, LF, CRLF, and Unicode line separators as newlines.
	code = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n").Replace(code)
	lines := strings.Split(code, "\n")
	if line < 1 || line > len(lines) {
		return errors.New(msg)
	}
	src := []rune(strings.ReplaceAll(lines[line-1], "\t", " "))
	// QuickJS columns count UTF-16 code units, not runes or screen cells.
	units, index := 1, 0
	for index < len(src) && units < column {
		units++
		if src[index] > 0xffff {
			units++
		}
		index++
	}
	if units != column {
		return fmt.Errorf("%s\n  %s", msg, string(src[:min(len(src), 200)]))
	}
	lo := max(0, index-100)
	hi := min(len(src), lo+200)
	prefix := ""
	if lo > 0 {
		prefix = "…"
	}
	width := ansi.StringWidth(prefix + string(src[lo:index]))
	return fmt.Errorf("%s\n  %s%s\n  %s^", msg, prefix, string(src[lo:hi]), strings.Repeat(" ", width))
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
