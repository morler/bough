// Package codemode provides the "codemode" service: a JS runtime with a
// global "tools" object that plugins register Go functions into. The
// engine is hidden behind the engine-independent VM/Object/Value handles
// in this package so extension plugins never import the engine.
package codemode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"

	"encoding/json"
	"github.com/andreylukin/bough/internal/agenttools"
	"github.com/andreylukin/bough/internal/hookmeta"
	"github.com/andreylukin/bough/kernel"
	"reflect"
)

// CodeMode is one persistent goja VM. Not safe for concurrent Run;
// a mutex serializes all access. The mutex is re-entrant for the
// goroutine that holds it (see lock): a Go tool called from inside Run
// may re-enter the VM (e.g. workers' tools.spawn running a subagent's
// code blocks), which is safe because the VM sits idle waiting for the
// native call to return. Cross-goroutine callers still serialize.
type CodeMode struct {
	mu      sync.Mutex
	owner   atomic.Int64 // goroutine id holding mu; 0 when free
	vm      *goja.Runtime
	tools   *goja.Object
	timeout time.Duration
	out     strings.Builder
	timer   *time.Timer     // innermost Run's interrupt timer; see Pause
	scoped  goja.Callable   // (src) => eval(src): per-block function scope
	runCtx  context.Context // the innermost RunCtx's context; Background between runs
	// rejected holds this run's Promises rejected with no handler yet.
	rejected []*goja.Promise

	docsMu sync.Mutex
	docs   []toolDoc // the prompt catalogue, in registration order
}

// toolDoc is one line of the runtime catalogue the model is shown.
// Keeping it next to the registration is the point: a tool that is
// mounted is documented, and one that is not cannot be advertised.
type toolDoc struct {
	name string
	line string
}

// nativeFrame is the Go-frame tail goja appends to a GoError message
// ("... at github.com/andreylukin/bough/plugins/tools.view (native)");
// noise to the model and the user, stripped by cleanErr.
var nativeFrame = regexp.MustCompile(` at github\.com/andreylukin/bough/\S+ \(native\)`)

// cleanErr strips native Go frames from a JS error message.
// nodeGlobals are the things a model reaches for when it mistakes this
// runtime for Node. goja has none of them, and "require is not
// defined" does not say why, so the error says what to use instead.
var nodeGlobals = map[string]string{
	"require": "there are no modules here — use tools.bash, tools.view, tools.write, tools.patch",
	"Buffer":  "no Buffer — tools.bash returns a string, and tools.write takes one",
	"process": "no process — the shell is tools.bash(\"…\")",
	"fetch":   "no fetch — run curl through tools.bash",
	"fs":      "no fs — read with tools.view, write with tools.write",
	"module":  "there are no modules here — everything is tools.*",
}

// nodeHint appends what to use instead when a ReferenceError names a
// Node global.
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
	// goja's StackOverflowError carries only the stack, no message.
	var so *goja.StackOverflowError
	if errors.As(err, &so) {
		return fmt.Errorf("RangeError: Maximum call stack size exceeded%s", nativeFrame.ReplaceAllString(err.Error(), ""))
	}
	msg := nativeFrame.ReplaceAllString(err.Error(), "")
	msg += nodeHint(msg)
	if msg != err.Error() {
		return fmt.Errorf("%s", msg)
	}
	return err
}

// syntaxAt matches goja's "Line L:C" position in a SyntaxError.
var syntaxAt = regexp.MustCompile(`Line (\d+):(\d+)`)

// withSource points a SyntaxError at the line it failed on. goja
// reports "Line 9:23 Unexpected identifier" and nothing else, which
// leaves the author — usually a model — to guess which of its own
// lines is wrong; it guesses badly and reruns the same broken block.
func withSource(code string, err error) error {
	if err == nil {
		return nil
	}
	msg := strings.Replace(err.Error(), "SyntaxError: SyntaxError:", "SyntaxError:", 1)
	m := syntaxAt.FindStringSubmatch(msg)
	if m == nil || !strings.Contains(msg, "SyntaxError") {
		return err
	}
	ln, _ := strconv.Atoi(m[1])
	col, _ := strconv.Atoi(m[2])
	lines := strings.Split(code, "\n")
	if ln < 1 || ln > len(lines) {
		return err
	}
	src := lines[ln-1]
	if len(src) > 200 { // keep the pointer meaningful on a long line
		lo := max(0, col-100)
		hi := min(len(src), lo+200)
		src, col = "…"+src[lo:hi], col-lo+1
	}
	caret := strings.Repeat(" ", max(col-1, 0)) + "^"
	return fmt.Errorf("%s\n  %s\n  %s", msg, src, caret)
}

// gid returns the current goroutine id (parsed from runtime.Stack),
// used only to detect same-goroutine re-entry in lock.
func gid() int64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	s := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	if i := strings.IndexByte(s, ' '); i > 0 {
		if id, err := strconv.ParseInt(s[:i], 10, 64); err == nil {
			return id
		}
	}
	return -1
}

// lock takes the VM mutex, or reports nested=true when this goroutine
// already holds it (a tool fn re-entering the VM mid-Run).
func (cm *CodeMode) lock() (nested bool) {
	g := gid()
	if cm.owner.Load() == g {
		return true
	}
	cm.mu.Lock()
	cm.owner.Store(g)
	return false
}

func (cm *CodeMode) unlock(nested bool) {
	if nested {
		return
	}
	cm.owner.Store(0)
	cm.mu.Unlock()
}

// New builds a VM with a "tools" object and a console.log that
// captures into the output buffer.
func New(timeout time.Duration) *CodeMode {
	cm := &CodeMode{vm: goja.New(), timeout: timeout}
	// Unbounded recursion fails fast with a RangeError instead of
	// growing the heap until the timeout interrupts it.
	cm.vm.SetMaxCallStackSize(10000)
	cm.tools = cm.vm.NewObject()
	cm.vm.Set("tools", cm.tools)
	cm.vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			cm.rejected = append(cm.rejected, p)
			return
		}
		cm.rejected = slices.DeleteFunc(cm.rejected, func(q *goja.Promise) bool { return q == p })
	})

	console := cm.vm.NewObject()
	console.Set("log", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, display(a))
		}
		cm.out.WriteString(strings.Join(parts, " ") + "\n")
		return goja.Undefined()
	})
	cm.vm.Set("console", console)

	// Each Run evaluates its block via direct eval inside a fresh
	// function call, so const/let/var/function declarations are scoped
	// to that block (a later block may reuse the names) while globals
	// (tools, console, anything assigned without a declaration) stay
	// shared. eval keeps the block's completion value.
	v, err := cm.vm.RunString("(function(__src){ return eval(__src) })")
	if err != nil {
		panic("codemode: scoped runner: " + err.Error())
	}
	cm.scoped, _ = goja.AssertFunction(v)
	return cm
}

// RegisterTool binds fn under tools.<name>. Tool fns have shape
// func(args...) (string, error); goja converts a non-nil trailing
// error into a JS exception.
func (cm *CodeMode) RegisterTool(name string, fn any) {
	nested := cm.lock()
	defer cm.unlock(nested)
	cm.tools.Set(name, fn)
}

// Describe records the one-line catalogue entry for tools.<name>
// (signature and what it returns). Re-describing a name replaces it,
// so a remount does not double up.
func (cm *CodeMode) Describe(name, line string) {
	cm.docsMu.Lock()
	defer cm.docsMu.Unlock()
	for i, d := range cm.docs {
		if d.name == name {
			cm.docs[i].line = line
			return
		}
	}
	cm.docs = append(cm.docs, toolDoc{name: name, line: line})
}

// Catalogue is every described tool as prompt bullets, in registration
// order (bash first, whatever a plugin added last at the end).
func (cm *CodeMode) Catalogue() string {
	cm.docsMu.Lock()
	defer cm.docsMu.Unlock()
	var b strings.Builder
	for _, d := range cm.docs {
		b.WriteString("- " + d.line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Run executes code with an interrupt after the timeout. Returns any
// console output plus the final expression value if non-undefined.
// Declarations are scoped to the block (see New); errors have their
// native Go frames stripped (cleanErr).
// A nested Run (a subagent's code block executing while the parent's
// block waits on its tool call) saves and restores the parent's console
// output around the child's; the child's ClearInterrupt may drop a
// concurrently-fired outer timeout (accepted v0), and the outer timer
// keeps ticking, so a long child run can still trip the parent's
// timeout.
func (cm *CodeMode) Run(code string) (string, error) {
	return cm.RunCtx(context.Background(), code)
}

// RunContext is the context of the run in progress: a host call that
// blocks (tools.bash) derives its own from it, so cancelling the turn
// kills the command instead of waiting for it. Background when idle.
func (cm *CodeMode) RunContext() context.Context {
	nested := cm.lock()
	defer cm.unlock(nested)
	if cm.runCtx == nil {
		return context.Background()
	}
	return cm.runCtx
}

// RunCtx is Run under ctx: the VM is interrupted when ctx is done and
// host calls see it through RunContext.
func (cm *CodeMode) RunCtx(ctx context.Context, code string) (string, error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	prevCtx := cm.runCtx
	cm.runCtx = ctx
	defer func() { cm.runCtx = prevCtx }()
	saved := ""
	if nested {
		saved = cm.out.String()
	}
	cm.out.Reset()
	prevRejected := cm.rejected
	cm.rejected = nil
	defer func() { cm.rejected = prevRejected }()

	timer := time.AfterFunc(cm.timeout, func() {
		cm.vm.Interrupt("codemode: timeout after " + cm.timeout.String())
	})
	prevTimer := cm.timer // nested Run: restore the parent's timer after
	cm.timer = timer
	cm.vm.ClearInterrupt() // a cancel that landed between runs must not abort this one
	cancelled := make(chan struct{})
	stopCancel := context.AfterFunc(ctx, func() { cm.Interrupt(); close(cancelled) })
	v, err := func() (v goja.Value, err error) {
		// A panicking Go tool must become the block's error, not kill bough.
		defer func() {
			if r := recover(); r != nil {
				v, err = nil, fmt.Errorf("codemode: tool panic: %v", r)
			}
		}()
		return cm.scoped(goja.Undefined(), cm.vm.ToValue(code))
	}()
	err = withSource(code, err)
	cm.timer = prevTimer
	timer.Stop()
	if !stopCancel() {
		// The cancel already fired: let its Interrupt land before the
		// clear, or a late one aborts the next run.
		<-cancelled
	}
	cm.vm.ClearInterrupt()

	out := cm.out.String()
	if nested {
		cm.out.Reset()
		cm.out.WriteString(saved)
	}
	if err != nil {
		return out, cleanErr(err)
	}
	// Promises (async tools) have settled by now — goja drains its job
	// queue before RunString returns. A rejection nobody handled is the
	// block's error wherever it happened; a returned value is reported.
	if len(cm.rejected) > 0 {
		return out, errors.New("uncaught (in promise) " + cm.rejected[0].Result().String())
	}
	if p, ok := exportPromise(v); ok && p.State() == goja.PromiseStateFulfilled {
		v = p.Result()
	}
	if v != nil && !goja.IsUndefined(v) {
		// A Promise as the block's value: a rejection is the block's
		// error, a fulfilment shows its result, never "[object Promise]".
		if p, ok := v.Export().(*goja.Promise); ok {
			switch p.State() {
			case goja.PromiseStateRejected:
				return out, fmt.Errorf("unhandled promise rejection: %s", display(p.Result()))
			case goja.PromiseStateFulfilled:
				v = p.Result()
			}
		}
		if v != nil && !goja.IsUndefined(v) {
			out += display(v)
		}
	}
	return out, nil
}

// Pause stops the current Run's interrupt timer so a tool may block on
// external input (e.g. tools.ask waiting on the user) longer than the
// script timeout; the returned resume re-arms a fresh full timeout.
// Only meaningful from inside a running tool (the VM goroutine, under
// the Run lock); outside a Run it is a no-op.
func (cm *CodeMode) Pause() func() {
	t := cm.timer
	if t == nil {
		return func() {}
	}
	t.Stop()
	return func() { t.Reset(cm.timeout) }
}

// Park is Pause for a tool that waits on something outside the VM
// (tools.ask on the user): it also lets go of the VM mutex until the
// returned resume retakes it, so another goroutine (a row remounting
// under /model) can register tools meanwhile instead of waiting out
// the answer. Call it from the VM goroutine inside a Run.
func (cm *CodeMode) Park() func() {
	resume := cm.Pause()
	g := gid()
	if cm.owner.Load() != g {
		return resume
	}
	cm.owner.Store(0)
	cm.mu.Unlock()
	return func() {
		cm.mu.Lock()
		cm.owner.Store(g)
		resume()
	}
}

// Owned reports whether the calling goroutine holds the VM: a host call
// made from a block (tools.bash) does, an engine's native call does not.
// A tool that waits on the person parks only in the first case.
func (cm *CodeMode) Owned() bool {
	return cm.owner.Load() == gid()
}

// Interrupt aborts the running script (the loop's turn cancel); the
// next Run clears it, so an interrupt landing between runs is inert.
func (cm *CodeMode) Interrupt() {
	cm.vm.Interrupt("codemode: cancelled")
}

// RunHook runs fileBody as the body of function(event){...} in the same
// VM (same mutex, same globals and tools.*) and calls it with event.
// A returned object comes back as map[string]any; no return (undefined
// or null) is nil, nil; a non-object return or JS exception is an error.
// Cancelling ctx (the loop's turn cancel) interrupts the hook.
func (cm *CodeMode) RunHook(ctx context.Context, fileBody string, event map[string]any) (map[string]any, error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	// Host calls made by the hook (tools.bash) see a hook context, so a
	// project session runs them on the host, not in the orb.
	prevCtx := cm.runCtx
	cm.runCtx = hookmeta.WithHost(ctx)
	defer func() { cm.runCtx = prevCtx }()

	v, err := cm.vm.RunString("(function(event){\n" + fileBody + "\n})")
	if err != nil {
		return nil, err
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return nil, fmt.Errorf("codemode: hook did not compile to a function")
	}

	timer := time.AfterFunc(cm.timeout, func() {
		cm.vm.Interrupt("codemode: hook timeout after " + cm.timeout.String())
	})
	stop := context.AfterFunc(ctx, func() { cm.vm.Interrupt("codemode: hook cancelled") })
	ret, err := fn(goja.Undefined(), cm.vm.ToValue(event))
	stop()
	timer.Stop()
	cm.vm.ClearInterrupt()
	if err != nil {
		return nil, err
	}
	if ret == nil || goja.IsUndefined(ret) || goja.IsNull(ret) {
		return nil, nil
	}
	m, ok := ret.Export().(map[string]any)
	if !ok {
		return nil, fmt.Errorf("codemode: hook returned %s, not an object", ret.ExportType())
	}
	return m, nil
}

// VM is the engine-independent handle extension plugins get inside
// WithVM: it creates JS objects, installs globals, evaluates files and
// interrupts running code. It wraps the CodeMode's runtime, so it stays
// valid while the CodeMode lives, but it may only be used while the VM
// mutex is held: inside WithVM, Run/RunCtx, or a host function called
// from JavaScript. Values obtained from it or from host-function
// arguments may be kept for later cm.Call calls.
type VM struct {
	rt *goja.Runtime
}

// Object is a JS object handle belonging to a VM.
type Object struct {
	vm  *VM
	obj *goja.Object
}

// Value is a JS value handle passed to host functions or returned by
// Object.Get. The zero Value is undefined.
type Value struct {
	vm *VM
	v  goja.Value
}

// HostFunc is a Go function callable from JS with engine-independent
// arguments and return value. A returned error is thrown as a JS string,
// as init scripts expect. Ordinary typed Go functions retain the engine's
// argument conversion and Go error handling.
type HostFunc func(args []Value) (Value, error)

// NewObject creates a new plain JS object in the VM.
func (vm *VM) NewObject() *Object {
	return &Object{vm: vm, obj: vm.rt.NewObject()}
}

// Undefined is the JS undefined value.
func (vm *VM) Undefined() Value {
	return Value{vm: vm, v: goja.Undefined()}
}

// FromGo converts a Go value to a JS value.
func (vm *VM) FromGo(v any) Value {
	return Value{vm: vm, v: vm.rt.ToValue(v)}
}

// SetGlobal assigns the global variable name.
func (vm *VM) SetGlobal(name string, v any) error {
	raw, err := vm.raw(v)
	if err != nil {
		return err
	}
	return vm.rt.Set(name, raw)
}

// DeleteGlobal removes the global variable name.
func (vm *VM) DeleteGlobal(name string) error {
	return vm.rt.GlobalObject().Delete(name)
}

// EvalFile evaluates src as a classic script named name in the global
// scope.
func (vm *VM) EvalFile(name, src string) error {
	_, err := vm.rt.RunScript(name, src)
	return err
}

// Interrupt aborts the running script with reason v. It may be called
// from another goroutine without holding the VM mutex.
func (vm *VM) Interrupt(v any) {
	vm.rt.Interrupt(v)
}

// ClearInterrupt clears a pending interrupt before the next run.
func (vm *VM) ClearInterrupt() {
	vm.rt.ClearInterrupt()
}

// raw converts an arbitrary Go value or codemode handle for the engine.
func (vm *VM) raw(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil // engine null, as before
	case Value:
		if x.v == nil {
			return goja.Undefined(), nil
		}
		if x.vm.rt != vm.rt {
			return nil, errors.New("codemode: value belongs to another VM")
		}
		return x.v, nil
	case *Object:
		if x == nil || x.obj == nil {
			return nil, nil
		}
		if x.vm.rt != vm.rt {
			return nil, errors.New("codemode: object belongs to another VM")
		}
		return x.obj, nil
	case HostFunc:
		return vm.hostFunc(x), nil
	default:
		return v, nil
	}
}

// hostFunc adapts a HostFunc to a native JS function.
func (vm *VM) hostFunc(fn HostFunc) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		args := make([]Value, len(call.Arguments))
		for i, a := range call.Arguments {
			args[i] = Value{vm: vm, v: a}
		}
		out, err := fn(args)
		if err != nil {
			panic(vm.rt.ToValue(err.Error()))
		}
		if out.v == nil {
			return goja.Undefined()
		}
		if out.vm.rt != vm.rt {
			panic(vm.rt.NewTypeError("codemode: returned value belongs to another VM"))
		}
		return out.v
	}
}

// Set assigns property name on the object. v may be a Value or *Object
// from this VM, a HostFunc, a plain Go value (including a typed Go
// function) converted by the engine, or nil for JS null.
func (o *Object) Set(name string, v any) error {
	if o == nil || o.obj == nil {
		return errors.New("codemode: set on nil object")
	}
	raw, err := o.vm.raw(v)
	if err != nil {
		return err
	}
	return o.obj.Set(name, raw)
}

// Get returns property name of the object; a missing property is
// undefined.
func (o *Object) Get(name string) Value {
	if o == nil || o.obj == nil {
		return Value{}
	}
	return Value{vm: o.vm, v: o.obj.Get(name)}
}

// Delete removes property name from the object.
func (o *Object) Delete(name string) error {
	if o == nil || o.obj == nil {
		return nil
	}
	return o.obj.Delete(name)
}

// Export converts the JS value to its Go representation.
func (v Value) Export() any {
	if v.v == nil {
		return nil
	}
	return v.v.Export()
}

// IsUndefined reports whether the value is JS undefined (or the zero
// Value).
func (v Value) IsUndefined() bool {
	return v.v == nil || goja.IsUndefined(v.v)
}

// IsCallable reports whether the value is a JS function.
func (v Value) IsCallable() bool {
	if v.v == nil {
		return false
	}
	_, ok := goja.AssertFunction(v.v)
	return ok
}

// Object returns the value as an object handle when it is a JS object.
func (v Value) Object() (*Object, bool) {
	if v.v == nil {
		return nil, false
	}
	obj, ok := v.v.(*goja.Object)
	if !ok || obj == nil {
		return nil, false
	}
	return &Object{vm: v.vm, obj: obj}, true
}

// WithVM runs fn with the VM handle and the shared tools object while
// holding the VM mutex. For extension plugins (init-js, mcp) that define
// globals or run whole scripts. Stored handles may be used later under
// the same VM lock, for example by Call.
func (cm *CodeMode) WithVM(fn func(vm *VM, tools *Object) error) error {
	nested := cm.lock()
	defer cm.unlock(nested)
	vm := &VM{rt: cm.vm}
	return fn(vm, &Object{vm: vm, obj: cm.tools})
}

// Call invokes a stored JS function with args (converted to JS values)
// under the VM mutex and the standard interrupt timeout. fn is a Value
// obtained from a host-function argument (or from WithVM). The result is
// exported to Go inside the lock; a JS exception or interrupt is an
// error, never a panic.
func (cm *CodeMode) Call(fn Value, args ...any) (out any, err error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("codemode: call panic: %v", r)
		}
	}()
	if fn.vm != nil && fn.vm.rt != cm.vm {
		return nil, errors.New("codemode: call: function belongs to another VM")
	}
	call, ok := goja.AssertFunction(fn.v)
	if !ok {
		return nil, errors.New("codemode: call: not a JS function")
	}
	gargs := make([]goja.Value, len(args))
	for i, a := range args {
		gargs[i] = cm.vm.ToValue(a)
	}
	v, err := func() (goja.Value, error) {
		done := make(chan struct{})
		timer := time.AfterFunc(cm.timeout, func() {
			cm.vm.Interrupt("codemode: call timeout after " + cm.timeout.String())
			close(done)
		})
		defer func() {
			// Do not let a late timer interrupt the next VM user.
			if !timer.Stop() {
				<-done
			}
			cm.vm.ClearInterrupt()
		}()
		return call(goja.Undefined(), gargs...)
	}()
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	return v.Export(), nil
}

type plugin struct{}

func init() {
	kernel.Register("codemode", func() kernel.Plugin { return plugin{} })
}

func (plugin) Name() string     { return "codemode" }
func (plugin) Inject() []string { return nil }

func (plugin) Apply(ctx *kernel.Context, cfg map[string]any) error {
	cm := New(StepTimeout())
	// bough.yml mounts agent-tools before this row: read here after it,
	// its arrival would remount codemode, and a new VM remounts every
	// row that registered a tool into the old one.
	if at, err := kernel.Get[agenttools.Registry](ctx, "agent-tools"); err == nil {
		off, err := at.Register(cm.nativeRunJS())
		if err != nil {
			return fmt.Errorf("codemode: %w", err)
		}
		ctx.Effect(off)
	}
	ctx.Provide("codemode", cm)
	return nil
}

// StepTimeout is how long one block may run: 30s, or
// $BOUGH_CODEMODE_TIMEOUT (a Go duration such as "2s") when set.
func StepTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("BOUGH_CODEMODE_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	return 30 * time.Second
}

// display renders one console.log argument the way the model needs to
// read it.
//
// goja's String() on an object is "[object Object]", and on an array of
// them "[object Object],[object Object],…" — which is what the model
// gets back for any tool that returns structured data, unless it
// remembers to wrap the call in JSON.stringify. Most tools return
// structured data, so most of the time that was a wasted step and a
// result nobody could use. Objects and arrays are rendered as indented
// JSON; everything else keeps String(), so a logged string is still
// bare text rather than a quoted one.
func display(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return v.String()
	}
	if o, ok := v.(*goja.Object); ok {
		switch o.ClassName() {
		case "Error", "RegExp", "Date", "Function":
			return v.String() // these export as {} (or a quoted Go time)
		}
	}
	exported := v.Export()
	if _, ok := exported.(*goja.Promise); ok {
		return v.String()
	}
	if b, ok := exported.([]byte); ok {
		return string(b) // output read from a command, not a structure
	}
	// Reflection, not a type switch on map[string]any: a tool written
	// in Go returns its OWN types — map[string]int, []string, a struct
	// — and goja exports them unchanged. Matching only the generic
	// containers left every one of those printing "[object Object]",
	// which is the shape this exists to fix.
	switch reflect.ValueOf(exported).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct, reflect.Pointer:
		b, err := json.MarshalIndent(exported, "", "  ")
		if err != nil {
			return v.String() // cycles, functions: better than nothing
		}
		return string(b)
	}
	return v.String()
}

func exportPromise(v goja.Value) (*goja.Promise, bool) {
	if v == nil {
		return nil, false
	}
	p, ok := v.Export().(*goja.Promise)
	return p, ok
}
