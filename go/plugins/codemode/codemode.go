package codemode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-quickjs/go-quickjs"

	"github.com/andreylukin/bough/internal/agenttools"
	"github.com/andreylukin/bough/internal/hookmeta"
	"github.com/andreylukin/bough/kernel"
)

// CodeMode is one persistent quickjs VM. The mutex is re-entrant for the
// goroutine that holds it, so a Go tool may run a nested code block while
// the outer script is waiting for that tool.
type CodeMode struct {
	mu        sync.Mutex
	owner     atomic.Int64
	vm        *quickjs.Runtime
	tools     *Object
	timeout   time.Duration
	out       strings.Builder
	scoped    Value
	undefined quickjs.Value
	active    atomic.Pointer[runState]
	parked    bool // under mu; an interpreter frame is suspended in a host callback

	docsMu sync.Mutex
	docs   []toolDoc
}

type toolDoc struct {
	name string
	line string
}

// runState belongs to one Run, RunHook or Call. Its context is also visible
// to host tools through RunContext. The timer can be paused without closing
// the context, which is what makes Pause different from cancellation.
type runState struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timer   *time.Timer
	timeout time.Duration
	reason  string
	parent  *runState

	mu       sync.Mutex
	done     bool
	paused   bool
	out      strings.Builder
	rejected []quickjs.Value
}

func newRunState(parent context.Context, parentRun *runState, timeout time.Duration, reason string) *runState {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancelCause(parent)
	rs := &runState{ctx: ctx, cancel: cancel, timeout: timeout, reason: reason, parent: parentRun}
	rs.timer = time.AfterFunc(timeout, func() {
		rs.mu.Lock()
		defer rs.mu.Unlock()
		if rs.done || rs.paused || rs.ctx.Err() != nil {
			return
		}
		rs.cancel(fmt.Errorf("%s%s", rs.reason, timeout))
	})
	return rs
}

func (rs *runState) pause() func() {
	rs.mu.Lock()
	if rs.done {
		rs.mu.Unlock()
		return func() {}
	}
	rs.paused = true
	if rs.timer != nil {
		rs.timer.Stop()
	}
	rs.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			rs.mu.Lock()
			defer rs.mu.Unlock()
			if !rs.done && rs.paused {
				rs.paused = false
				if rs.timer != nil {
					rs.timer.Reset(rs.timeout)
				}
			}
		})
	}
}

func (rs *runState) close() {
	rs.mu.Lock()
	if rs.done {
		rs.mu.Unlock()
		return
	}
	rs.done = true
	rs.timer.Stop()
	rs.mu.Unlock()
	rs.cancel(context.Canceled)
}

// gid returns the current goroutine id for same-goroutine re-entry detection.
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

func (cm *CodeMode) handle() *VM {
	return &VM{rt: cm.vm, undefined: cm.undefined, cm: cm}
}

// New builds a VM with tools and a console.log that captures its output.
func New(timeout time.Duration) *CodeMode {
	rt := quickjs.New(quickjs.WithMaxCallDepth(8192))
	undefined := undefinedFor(rt)
	cm := &CodeMode{vm: rt, timeout: timeout, undefined: undefined}
	vm := cm.handle()
	cm.tools = vm.NewObject()
	if err := vm.SetGlobal("tools", cm.tools); err != nil {
		panic("codemode: tools: " + err.Error())
	}
	console := vm.NewObject()
	if err := console.Set("log", HostFunc(func(args []Value) (Value, error) {
		parts := make([]string, 0, len(args))
		for _, arg := range args {
			parts = append(parts, displayValue(arg))
		}
		line := strings.Join(parts, " ") + "\n"
		if run := cm.active.Load(); run != nil {
			run.out.WriteString(line)
		} else {
			cm.out.WriteString(line)
		}
		return vm.Undefined(), nil
	})); err != nil {
		panic("codemode: console.log: " + err.Error())
	}
	if err := vm.SetGlobal("console", console); err != nil {
		panic("codemode: console: " + err.Error())
	}
	scoped, err := rt.Eval("(function(__src){ return eval(__src) })")
	if err != nil {
		panic("codemode: scoped runner: " + err.Error())
	}
	if !scoped.IsFunction() {
		panic("codemode: scoped runner did not compile to a function")
	}
	cm.scoped = vm.wrapValue(scoped)
	rt.OnUnhandledRejection(func(reason quickjs.Value) {
		if run := cm.active.Load(); run != nil {
			run.rejected = append(run.rejected, reason)
		}
	})
	return cm
}

// RegisterTool binds fn under tools.<name>.
func (cm *CodeMode) RegisterTool(name string, fn any) {
	nested := cm.lock()
	defer cm.unlock(nested)
	_ = cm.tools.Set(name, fn)
}

// Describe records the one-line catalogue entry for tools.<name>.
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

// Catalogue returns the prompt bullets in registration order.
func (cm *CodeMode) Catalogue() string {
	cm.docsMu.Lock()
	defer cm.docsMu.Unlock()
	var b strings.Builder
	for _, d := range cm.docs {
		b.WriteString("- " + d.line + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (cm *CodeMode) Run(code string) (string, error) {
	return cm.RunCtx(context.Background(), code)
}

// RunContext returns the innermost active run's context, or Background when
// idle. Nested runs restore the parent context on return.
func (cm *CodeMode) RunContext() context.Context {
	nested := cm.lock()
	defer cm.unlock(nested)
	if run := cm.active.Load(); run != nil {
		return run.ctx
	}
	return context.Background()
}

type cancelledError struct{ cause error }

func (e cancelledError) Error() string { return "codemode: cancelled" }
func (e cancelledError) Unwrap() error { return e.cause }

// runError maps quickjs's context errors back to codemode's stable text while
// retaining the original context error for errors.Is callers.
func (cm *CodeMode) runError(rs *runState, err error) error {
	if err == nil {
		return nil
	}
	var syntax *quickjs.SyntaxError
	if errors.As(err, &syntax) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		for current := rs; current != nil; current = current.parent {
			cause := context.Cause(current.ctx)
			if cause == nil {
				continue
			}
			if cause == context.Canceled || cause == context.DeadlineExceeded {
				return cancelledError{cause}
			}
			return cause
		}
	}
	return cleanErr(err)
}

// settle awaits a returned promise only after the script has returned;
// quickjs explicitly forbids Await from inside a running script.
func (cm *CodeMode) settle(rs *runState, value Value) (Value, error) {
	if !isPromise(value) {
		return value, nil
	}
	raw, err := value.raw().Await(rs.ctx)
	if err != nil {
		if errors.Is(err, quickjs.ErrNeverSettles) {
			return value, nil
		}
		var jsErr *quickjs.Error
		if errors.As(err, &jsErr) {
			return value, fmt.Errorf("unhandled promise rejection: %s", displayValue(cm.handle().wrapValue(jsErr.Value())))
		}
		return value, err
	}
	return cm.handle().wrapValue(raw), nil
}

// RunCtx executes code with a timeout and context cancellation. Each run has
// its own output and rejection list, so nested and parked runs cannot mix them.
func (cm *CodeMode) RunCtx(ctx context.Context, code string) (out string, err error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	if err := cm.checkScriptEntry(); err != nil {
		return "", err
	}
	previous := cm.active.Load()
	rs := newRunState(ctx, previous, cm.timeout, "codemode: timeout after ")
	cm.active.Store(rs)
	defer func() {
		if p := recover(); p != nil {
			out = rs.out.String()
			err = fmt.Errorf("codemode: run panic: %v", p)
		}
		rs.close()
		cm.active.Store(previous)
	}()

	raw, runErr := cm.scoped.raw().CallContext(rs.ctx, code)
	if runErr == nil {
		runErr = cm.vm.RunJobsContext(rs.ctx)
	}
	if runErr != nil {
		msg := runErr.Error()
		if strings.HasPrefix(msg, "SyntaxError: ") {
			// Direct eval wraps parser errors as JS exceptions and drops
			// their typed position. Check only on failure, and don't
			// annotate a different error (e.g. from nested eval).
			if checked := cm.vm.CheckSyntax(code); checked != nil && checked.Error() == "quickjs: "+msg {
				return rs.out.String(), withSource(code, checked)
			}
		}
		if strings.Contains(msg, "undefined is not a function") {
			matches := toolCallPattern.FindAllStringSubmatch(code, -1)
			if len(matches) > 0 {
				return rs.out.String(), fmt.Errorf("TypeError: tools.%s is not a function", matches[len(matches)-1][1])
			}
		}
		return rs.out.String(), cm.runError(rs, runErr)
	}
	value := cm.handle().wrapValue(raw)
	value, err = cm.settle(rs, value)
	if err != nil {
		return rs.out.String(), cm.runError(rs, err)
	}
	if len(rs.rejected) > 0 {
		return rs.out.String(), fmt.Errorf("uncaught (in promise) %s", displayValue(cm.handle().wrapValue(rs.rejected[0])))
	}
	out = rs.out.String()
	if !value.IsUndefined() {
		out += displayValue(value)
	}
	return out, nil
}

// Pause stops the current run's timeout. The returned resume arms a fresh
// full timeout; outside a run it is a no-op.
func (cm *CodeMode) Pause() func() {
	if run := cm.active.Load(); run != nil {
		return run.pause()
	}
	return func() {}
}

// Park pauses the timeout and releases the VM mutex until the returned resume
// reacquires it. It is intended for a host tool waiting on external input.
func (cm *CodeMode) Park() func() {
	resume := cm.Pause()
	g := gid()
	if cm.owner.Load() != g || cm.parked {
		return resume
	}
	cm.parked = true
	cm.owner.Store(0)
	cm.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			cm.mu.Lock()
			cm.parked = false
			cm.owner.Store(g)
			resume()
		})
	}
}

// A parked host callback still owns interpreter frames. A distinct script
// must not suspend more frames over them and then resume out of order.
func (cm *CodeMode) checkScriptEntry() error {
	if cm.parked {
		return errors.New("codemode: another script is waiting for a host tool")
	}
	return nil
}

// Owned reports whether the calling goroutine holds the VM.
func (cm *CodeMode) Owned() bool { return cm.owner.Load() == gid() }

// Interrupt cancels the active run. Between runs it is inert.
func (cm *CodeMode) Interrupt() { cm.interrupt(errors.New("codemode: cancelled")) }

func (cm *CodeMode) interrupt(err error) {
	if run := cm.active.Load(); run != nil {
		run.cancel(err)
	}
}

// RunHook runs fileBody as the body of function(event){...} in the same VM.
func (cm *CodeMode) RunHook(ctx context.Context, fileBody string, event map[string]any) (result map[string]any, err error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	if err := cm.checkScriptEntry(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = hookmeta.WithHost(ctx)
	previous := cm.active.Load()
	rs := newRunState(ctx, previous, cm.timeout, "codemode: hook timeout after ")
	cm.active.Store(rs)
	defer func() {
		if p := recover(); p != nil {
			result = nil
			err = fmt.Errorf("codemode: hook panic: %v", p)
		}
		rs.close()
		cm.active.Store(previous)
	}()

	vm := cm.handle()
	raw, runErr := cm.vm.EvalFileContext(rs.ctx, "hook.js", "(function(event){\n"+fileBody+"\n})")
	if runErr != nil {
		return nil, cm.runError(rs, runErr)
	}
	fn := vm.wrapValue(raw)
	if !fn.IsCallable() {
		return nil, errors.New("codemode: hook did not compile to a function")
	}
	raw, runErr = fn.raw().CallContext(rs.ctx, event)
	if runErr == nil {
		runErr = cm.vm.RunJobsContext(rs.ctx)
	}
	if runErr != nil {
		return nil, cm.runError(rs, runErr)
	}
	if len(rs.rejected) > 0 {
		return nil, fmt.Errorf("uncaught (in promise) %s", displayValue(vm.wrapValue(rs.rejected[0])))
	}
	if raw.IsNullish() {
		return nil, nil
	}
	value := vm.wrapValue(raw)
	if isPromise(value) || !raw.IsObject() || raw.IsFunction() {
		return nil, fmt.Errorf("codemode: hook returned %s, not an object", raw.Kind())
	}
	exported := exportValue(value)
	object, ok := exported.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("codemode: hook returned %s, not an object", raw.Kind())
	}
	return object, nil
}

// WithVM runs fn with the VM handle and shared tools object while holding
// the VM mutex.
func (cm *CodeMode) WithVM(fn func(vm *VM, tools *Object) error) error {
	nested := cm.lock()
	defer cm.unlock(nested)
	return fn(cm.handle(), cm.tools)
}

// Call invokes a stored JS function with the standard timeout.
func (cm *CodeMode) Call(fn Value, args ...any) (out any, err error) {
	nested := cm.lock()
	defer cm.unlock(nested)
	if err := cm.checkScriptEntry(); err != nil {
		return nil, err
	}
	if !fn.IsCallable() {
		return nil, errors.New("codemode: call: not a JS function")
	}
	vm := cm.handle()
	rawFn, err := vm.raw(fn)
	if err != nil {
		return nil, err
	}
	function, ok := rawFn.(quickjs.Value)
	if !ok || !function.IsFunction() {
		return nil, errors.New("codemode: call: not a JS function")
	}
	converted := make([]any, len(args))
	for i, arg := range args {
		converted[i], err = vm.raw(arg)
		if err != nil {
			return nil, err
		}
	}
	previous := cm.active.Load()
	rs := newRunState(context.Background(), previous, cm.timeout, "codemode: call timeout after ")
	cm.active.Store(rs)
	defer func() {
		if p := recover(); p != nil {
			out = nil
			err = fmt.Errorf("codemode: call panic: %v", p)
		}
		rs.close()
		cm.active.Store(previous)
	}()
	raw, runErr := function.CallContext(rs.ctx, converted...)
	if runErr == nil {
		runErr = cm.vm.RunJobsContext(rs.ctx)
	}
	if runErr != nil {
		return nil, cm.runError(rs, runErr)
	}
	value := vm.wrapValue(raw)
	value, err = cm.settle(rs, value)
	if err != nil {
		return nil, cm.runError(rs, err)
	}
	if len(rs.rejected) > 0 {
		return nil, fmt.Errorf("uncaught (in promise) %s", displayValue(vm.wrapValue(rs.rejected[0])))
	}
	if value.IsUndefined() || value.raw().IsNull() {
		return nil, nil
	}
	return exportValue(value), nil
}

type plugin struct{}

func init() {
	kernel.Register("codemode", func() kernel.Plugin { return plugin{} })
}

func (plugin) Name() string     { return "codemode" }
func (plugin) Inject() []string { return nil }

func (plugin) Apply(ctx *kernel.Context, cfg map[string]any) error {
	cm := New(StepTimeout())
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

// StepTimeout is how long one block may run: 30s, or the positive Go duration
// in BOUGH_CODEMODE_TIMEOUT.
func StepTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("BOUGH_CODEMODE_TIMEOUT")); err == nil && d > 0 {
		return d
	}
	return 30 * time.Second
}
