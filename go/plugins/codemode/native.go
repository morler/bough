package codemode

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/go-quickjs/go-quickjs"

	"github.com/andreylukin/bough/internal/agenttools"
)

// RunJSName is the native tool that runs a code block. The engine offers
// it only when its row says `tools: both`, and projects its calls as the
// loop's code/result pair.
const RunJSName = "run_js"

// nativeRunJS is a code block as a native tool: the session's own VM,
// with tools.* as the loop binds them. Parallel calls queue on the VM's
// mutex, since each arrives on its own goroutine; cancelling the call
// interrupts the block, as Esc interrupts the loop's.
func (cm *CodeMode) nativeRunJS() agenttools.Tool {
	return agenttools.Tool{
		Name: RunJSName,
		Description: "Run a JavaScript program in bough's code-mode VM, where every tools.* function (tools.bash, tools.view, …) is an ordinary synchronous call: tools return their values directly, with no await needed. " +
			"What it prints with console.log, and its last expression, come back. Use it to chain several steps whose intermediate output you do not need to read. Top-level await is a SyntaxError. Async functions and Promises work, but there is no host event loop, timers, async I/O, or Node API. Globals persist between runs.",
		Schema: agenttools.Object([]string{"code"}, map[string]any{
			"code": agenttools.Prop("string", "the program"),
		}),
		Detail: func(args json.RawMessage) string {
			var a struct{ Code string }
			_ = json.Unmarshal(args, &a)
			line, _, _ := strings.Cut(strings.TrimSpace(a.Code), "\n")
			return line
		},
		Call: func(ctx context.Context, c agenttools.Call) (agenttools.Result, error) {
			var a struct {
				Code string `json:"code"`
			}
			if err := agenttools.Decode(RunJSName, c.Args, &a); err != nil {
				return agenttools.Result{}, err
			}
			out, err := cm.RunCtx(ctx, a.Code)
			if err != nil {
				return agenttools.Result{Text: out, Error: err.Error()}, nil
			}
			return agenttools.Result{Text: out}, nil
		},
	}
}

// wrapValue wraps a raw quickjs value without inventing VM ownership.
// quickjs.Value's zero value is numeric zero; Value's zero value remains
// undefined through the codemode handle's zero check.
func wrapValue(v quickjs.Value) Value {
	return Value{v: v}
}

// wrapValue binds a raw value to vm. The CodeMode runtime can use this
// method when it needs ownership checks as well as the raw value.
func (vm *VM) wrapValue(v quickjs.Value) Value {
	out := wrapValue(v)
	out.vm = vm
	return out
}

// raw returns the underlying quickjs value. A completely zero Value has no
// runtime context; callers converting it must substitute their VM's undefined
// rather than passing quickjs.Value{} to the engine.
func (v Value) raw() quickjs.Value {
	return v.v
}

// isZero distinguishes the codemode zero Value from a real JavaScript zero.
// go-quickjs v0.50.1's Value is comparable; a runtime-backed zero has a
// non-nil runtime and therefore does not equal quickjs.Value{}.
func (v Value) isZero() bool {
	return v.v == (quickjs.Value{})
}
