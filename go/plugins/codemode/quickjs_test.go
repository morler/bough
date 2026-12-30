package codemode

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-quickjs/go-quickjs"
)

// Keep the new engine exercised while codemode still runs on goja.
func TestQuickJSRuntimeSmoke(t *testing.T) {
	t.Parallel()

	rt := quickjs.New()
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close QuickJS runtime: %v", err)
		}
	})
	value, err := rt.Eval("new Intl.NumberFormat('en-US').format(1234)")
	if err != nil {
		t.Fatalf("evaluate QuickJS program: %v", err)
	}
	if got := value.String(); got != "1,234" {
		t.Errorf("format number with QuickJS: got %q, want %q", got, "1,234")
	}
}

// This is the scoped-eval mechanism planned for codemode, tested directly
// against the pinned engine rather than through an unfinished migration.
func TestQuickJSScopedEvalKeepsBlockDeclarations(t *testing.T) {
	rt := quickjs.New()
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close QuickJS runtime: %v", err)
		}
	})
	scoped, err := rt.Eval(`(function(__src){ return eval(__src) })`)
	if err != nil {
		t.Fatal(err)
	}
	if !scoped.IsFunction() {
		t.Fatal("scoped eval did not return a function")
	}
	for _, tc := range []struct{ code, want string }{
		{`const x = 1; let y = 2; var z = 3; x + y + z`, "6"},
		{`const x = 10; let y = 20; var z = 30; x + y + z`, "60"},
		{`shared = 41`, "41"},
		{`shared + 1`, "42"},
	} {
		value, err := scoped.Call(tc.code)
		if err != nil {
			t.Errorf("Call(%q): %v", tc.code, err)
			continue
		}
		if got := value.String(); got != tc.want {
			t.Errorf("Call(%q) = %q, want %q", tc.code, got, tc.want)
		}
	}
}

// EvalContext is the replacement for goja's Interrupt/ClearInterrupt pair.
// Cancellation must stop the current script without closing the runtime.
func TestQuickJSEvalContextCancellationLeavesRuntimeReusable(t *testing.T) {
	rt := quickjs.New()
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Errorf("close QuickJS runtime: %v", err)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	defer timer.Stop()
	if _, err := rt.EvalContext(ctx, `for (;;) {}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("EvalContext error = %v, want context.Canceled", err)
	}
	value, err := rt.Eval(`1 + 1`)
	if err != nil || value.String() != "2" {
		t.Fatalf("runtime after cancellation = %q, %v; want 2", value.String(), err)
	}
}

// Pin the upstream v0.50.1 trap explicitly: codemode must create an actual
// undefined value instead of treating a zero quickjs.Value as undefined.
func TestQuickJSZeroValueIsNumberZero(t *testing.T) {
	var zero quickjs.Value
	if got := zero.Kind(); got != quickjs.KindNumber {
		t.Fatalf("zero Kind = %v, want %v", got, quickjs.KindNumber)
	}
	if got := zero.String(); got != "0" {
		t.Fatalf("zero String = %q, want 0", got)
	}
	if zero.IsUndefined() {
		t.Fatal("zero quickjs.Value must not be used as undefined")
	}
}
