package codemode

import (
	"testing"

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
