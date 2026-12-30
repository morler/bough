package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/go-quickjs/go-quickjs"
)

// VM is the engine-independent handle extension plugins get inside WithVM.
type VM struct {
	rt        *quickjs.Runtime
	undefined quickjs.Value
	cm        *CodeMode
}

// Object is a JS object handle belonging to a VM.
type Object struct {
	vm  *VM
	obj quickjs.Value
}

// Value is a JS value handle. Its zero value is undefined; quickjs.Value's
// own zero value is numeric zero, so isZero is the sentinel check.
type Value struct {
	vm *VM
	v  quickjs.Value
}

// HostFunc is a Go function callable from JS with engine-independent
// arguments and return value.
type HostFunc func(args []Value) (Value, error)

func isZeroQuick(v quickjs.Value) bool { return v == (quickjs.Value{}) }

func undefinedFor(rt *quickjs.Runtime) quickjs.Value {
	if rt == nil {
		return quickjs.Value{}
	}
	v, err := rt.Eval("undefined")
	if err != nil {
		return quickjs.Value{}
	}
	return v
}

func (vm *VM) undefinedValue() quickjs.Value {
	if vm == nil || vm.rt == nil {
		return quickjs.Value{}
	}
	if isZeroQuick(vm.undefined) {
		vm.undefined = undefinedFor(vm.rt)
	}
	return vm.undefined
}

// NewObject creates a new plain JS object in the VM.
func (vm *VM) NewObject() *Object {
	if vm == nil || vm.rt == nil {
		return &Object{}
	}
	return &Object{vm: vm, obj: vm.rt.NewObject()}
}

// adaptToolValue copies nested tool namespaces while adapting their
// functions. Passing a map directly to QuickJS would bypass our nullish,
// panic and error conversion for every nested function. The seen set
// leaves cycles for QuickJS's encoder to reject instead of recursing in Go.
func (vm *VM) adaptToolValue(v any, seen map[uintptr]bool) (any, error) {
	if namespace, ok := v.(map[string]any); ok {
		if namespace == nil {
			return namespace, nil
		}
		ptr := reflect.ValueOf(namespace).Pointer()
		if seen[ptr] {
			return namespace, nil
		}
		seen[ptr] = true
		defer delete(seen, ptr)
		adapted := make(map[string]any, len(namespace))
		for name, value := range namespace {
			raw, err := vm.adaptToolValue(value, seen)
			if err != nil {
				return nil, err
			}
			adapted[name] = raw
		}
		return adapted, nil
	}
	return vm.raw(v)
}

// Undefined is the JS undefined value.
func (vm *VM) Undefined() Value {
	if vm == nil {
		return Value{}
	}
	return vm.wrapValue(vm.undefinedValue())
}

// FromGo converts a Go value to a JS value.
func (vm *VM) FromGo(v any) (out Value) {
	out = vm.Undefined()
	if vm == nil || vm.rt == nil {
		return out
	}
	defer func() {
		if recover() != nil {
			out = vm.Undefined()
		}
	}()
	raw, err := vm.raw(v)
	if err != nil {
		return out
	}
	encoded, err := vm.rt.Encode(raw)
	if err != nil {
		return out
	}
	return vm.wrapValue(encoded)
}

// SetGlobal assigns the global variable name.
func (vm *VM) SetGlobal(name string, v any) (err error) {
	if vm == nil || vm.rt == nil {
		return errors.New("codemode: set global on nil VM")
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("codemode: set global panic: %v", p)
		}
	}()
	raw, err := vm.raw(v)
	if err != nil {
		return err
	}
	return vm.rt.Set(name, raw)
}

// DeleteGlobal removes the global variable name.
func (vm *VM) DeleteGlobal(name string) (err error) {
	if vm == nil || vm.rt == nil {
		return errors.New("codemode: delete global on nil VM")
	}
	_, err = vm.rt.Eval("delete globalThis[" + quoteJS(name) + "]")
	return err
}

// EvalFile evaluates src as a classic script named name in the global scope.
func (vm *VM) EvalFile(name, src string) error {
	return vm.EvalFileContext(context.Background(), name, src)
}

// EvalFileContext bounds the file evaluation without interrupting later runs.
func (vm *VM) EvalFileContext(ctx context.Context, name, src string) error {
	if vm == nil || vm.rt == nil {
		return errors.New("codemode: eval on nil VM")
	}
	if vm.cm == nil {
		_, err := vm.rt.EvalFileContext(ctx, name, src)
		return err
	}
	previous := vm.cm.active.Load()
	ctx, cancel := context.WithCancelCause(ctx)
	run := &runState{ctx: ctx, cancel: cancel, parent: previous}
	vm.cm.active.Store(run)
	defer func() {
		vm.cm.active.Store(previous)
		cancel(context.Canceled)
	}()
	_, err := vm.rt.EvalFileContext(ctx, name, src)
	return vm.cm.runError(run, err)
}

// Interrupt cancels the current run, if one is active.
func (vm *VM) Interrupt(v any) {
	if vm == nil || vm.cm == nil {
		return
	}
	if v == nil {
		vm.cm.Interrupt()
		return
	}
	vm.cm.interrupt(fmt.Errorf("%v", v))
}

// ClearInterrupt is retained for compatibility. Contexts are per run.
func (vm *VM) ClearInterrupt() {}

func foreignValueError(err error, kind string) error {
	if errors.Is(err, quickjs.ErrForeignValue) {
		return fmt.Errorf("codemode: %s belongs to another VM", kind)
	}
	return err
}

// raw converts an arbitrary Go value or codemode handle for the engine.
func (vm *VM) raw(v any) (any, error) {
	if vm == nil || vm.rt == nil {
		return nil, errors.New("codemode: nil VM")
	}
	if _, ok := v.(map[string]any); ok {
		return vm.adaptToolValue(v, make(map[uintptr]bool))
	}
	switch x := v.(type) {
	case nil:
		return nil, nil
	case Value:
		if x.isZero() {
			return vm.undefinedValue(), nil
		}
		if x.vm != nil && x.vm.rt != vm.rt {
			return nil, errors.New("codemode: value belongs to another VM")
		}
		raw := x.raw()
		if isZeroQuick(raw) {
			raw = vm.undefinedValue()
		}
		if _, err := vm.rt.Encode(raw); err != nil {
			return nil, foreignValueError(err, "value")
		}
		return raw, nil
	case *Value:
		if x == nil {
			return nil, nil
		}
		return vm.raw(*x)
	case *Object:
		if x == nil || isZeroQuick(x.obj) {
			return nil, nil
		}
		if x.vm != nil && x.vm.rt != vm.rt {
			return nil, errors.New("codemode: object belongs to another VM")
		}
		if _, err := vm.rt.Encode(x.obj); err != nil {
			return nil, foreignValueError(err, "object")
		}
		return x.obj, nil
	case quickjs.Value:
		if isZeroQuick(x) {
			return vm.undefinedValue(), nil
		}
		if _, err := vm.rt.Encode(x); err != nil {
			return nil, foreignValueError(err, "value")
		}
		return x, nil
	case HostFunc:
		return vm.hostFunc(x), nil
	default:
		if v != nil && reflect.TypeOf(v).Kind() == reflect.Func {
			return vm.goFunc(reflect.ValueOf(v)), nil
		}
		return v, nil
	}
}

func throwHostString(rt *quickjs.Runtime, message string) error {
	v, err := rt.Encode(message)
	if err != nil {
		return err
	}
	return rt.Throw(v)
}

// hostFunc adapts HostFunc without allowing a panic to unwind quickjs.
func (vm *VM) hostFunc(fn HostFunc) func(*quickjs.Runtime, ...quickjs.Value) (quickjs.Value, error) {
	return func(callRT *quickjs.Runtime, args ...quickjs.Value) (out quickjs.Value, err error) {
		if callRT == nil && vm != nil {
			callRT = vm.rt
		}
		if callRT == nil {
			return quickjs.Value{}, errors.New("codemode: nil QuickJS runtime")
		}
		owner := vm
		if owner == nil || owner.rt != callRT {
			owner = &VM{rt: callRT}
		}
		undefined := owner.undefinedValue()
		defer func() {
			if p := recover(); p != nil {
				out = undefined
				err = callRT.ThrowError("codemode: tool panic: %v", p)
			}
		}()
		values := make([]Value, len(args))
		for i, arg := range args {
			values[i] = owner.wrapValue(arg)
		}
		result, callErr := fn(values)
		if callErr != nil {
			return undefined, throwHostString(callRT, callErr.Error())
		}
		if result.isZero() {
			return undefined, nil
		}
		if result.vm != nil && result.vm.rt != callRT {
			return undefined, callRT.ThrowTypeError("codemode: returned value belongs to another VM")
		}
		raw := result.raw()
		if isZeroQuick(raw) {
			raw = undefined
		}
		if _, encodeErr := callRT.Encode(raw); encodeErr != nil {
			return undefined, encodeErr
		}
		return raw, nil
	}
}

// Set assigns property name on the object.
func (o *Object) Set(name string, v any) (err error) {
	if o == nil || isZeroQuick(o.obj) {
		return errors.New("codemode: set on nil object")
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("codemode: set panic: %v", p)
		}
	}()
	var raw any
	if o.vm != nil {
		raw, err = o.vm.raw(v)
	} else {
		raw, err = o.objectRaw(v)
	}
	if err != nil {
		return err
	}
	return o.obj.Set(name, raw)
}

func (o *Object) objectRaw(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case Value:
		if x.isZero() {
			return undefinedFromObject(o.obj)
		}
		return x.raw(), nil
	case *Value:
		if x == nil {
			return nil, nil
		}
		return o.objectRaw(*x)
	case *Object:
		if x == nil || isZeroQuick(x.obj) {
			return nil, nil
		}
		return x.obj, nil
	case quickjs.Value:
		if isZeroQuick(x) {
			return undefinedFromObject(o.obj)
		}
		return x, nil
	case HostFunc:
		return (&VM{}).hostFunc(x), nil
	default:
		if v != nil && reflect.TypeOf(v).Kind() == reflect.Func {
			return (&VM{}).goFunc(reflect.ValueOf(v)), nil
		}
		return v, nil
	}
}

func undefinedFromObject(obj quickjs.Value) (quickjs.Value, error) {
	for i := 0; i < 8; i++ {
		v, err := obj.Get(fmt.Sprintf("__bough_codemode_missing_%d", i))
		if err == nil && v.IsUndefined() {
			return v, nil
		}
		if err != nil {
			break
		}
	}
	return quickjs.Value{}, errors.New("codemode: cannot obtain undefined from object")
}

// Get returns property name of the object; a missing property is undefined.
func (o *Object) Get(name string) (out Value) {
	if o == nil || isZeroQuick(o.obj) {
		return Value{}
	}
	defer func() {
		if recover() != nil {
			out = Value{}
		}
	}()
	raw, err := o.obj.Get(name)
	if err != nil {
		return Value{}
	}
	if o.vm != nil {
		return o.vm.wrapValue(raw)
	}
	return wrapValue(raw)
}

// Delete removes property name from the object.
func (o *Object) Delete(name string) (err error) {
	if o == nil || isZeroQuick(o.obj) {
		return nil
	}
	if o.vm == nil || o.vm.rt == nil {
		return errors.New("codemode: delete on object without VM")
	}
	return deleteObjectProperty(o.vm.rt, o.obj, name)
}

func quoteJS(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var coreDeleteSeq atomic.Uint64

func deleteObjectProperty(rt *quickjs.Runtime, obj quickjs.Value, name string) error {
	temporary := fmt.Sprintf("__bough_codemode_delete_%d", coreDeleteSeq.Add(1))
	if err := rt.Set(temporary, obj); err != nil {
		return err
	}
	defer func() {
		_, _ = rt.Eval("delete globalThis[" + quoteJS(temporary) + "]")
	}()
	_, err := rt.Eval("delete globalThis[" + quoteJS(temporary) + "][" + quoteJS(name) + "]")
	return err
}

// Export converts the JS value to its Go representation.
func (v Value) Export() any {
	if v.isZero() {
		return nil
	}
	raw := v.raw()
	if raw.IsUndefined() || raw.IsNull() {
		return nil
	}
	var out any
	if err := raw.Decode(&out); err != nil {
		return nil
	}
	return out
}

// IsUndefined reports whether the value is JS undefined (or the zero Value).
func (v Value) IsUndefined() bool {
	return v.isZero() || v.raw().IsUndefined()
}

// IsCallable reports whether the value is a JS function.
func (v Value) IsCallable() bool {
	return !v.isZero() && v.raw().IsFunction()
}

// Object returns the value as an object handle when it is a JS object.
func (v Value) Object() (*Object, bool) {
	if v.isZero() {
		return nil, false
	}
	raw := v.raw()
	if !raw.IsObject() {
		return nil, false
	}
	return &Object{vm: v.vm, obj: raw}, true
}

// goTool describes the reflection metadata for an ordinary Go function.
type goTool struct {
	fn           reflect.Value
	typ          reflect.Type
	firstArg     int
	fixed        int
	rest         reflect.Type
	wantsRuntime bool
	variadic     bool
	returnsError bool
}

var (
	quickjsValueType      = reflect.TypeOf(quickjs.Value{})
	codemodeValueType     = reflect.TypeOf(Value{})
	codemodeObjectPtrType = reflect.TypeOf((*Object)(nil))
	nativeErrorType       = reflect.TypeOf((*error)(nil)).Elem()
	nativeRuntimeType     = reflect.TypeOf((*quickjs.Runtime)(nil))
)

func makeGoTool(fn reflect.Value) *goTool {
	t := fn.Type()
	tool := &goTool{fn: fn, typ: t}
	if t.NumIn() > 0 && t.In(0) == nativeRuntimeType {
		tool.wantsRuntime = true
		tool.firstArg = 1
	}
	tool.returnsError = t.NumOut() > 0 && t.Out(t.NumOut()-1) == nativeErrorType
	tool.variadic = t.IsVariadic()
	tool.fixed = t.NumIn() - tool.firstArg
	if tool.variadic {
		tool.fixed--
		tool.rest = t.In(tool.fixed + tool.firstArg).Elem()
	}
	return tool
}

// goFunc binds an ordinary typed Go function with a recover boundary.
func (vm *VM) goFunc(fn reflect.Value) any {
	tool := makeGoTool(fn)
	return func(callRT *quickjs.Runtime, args ...quickjs.Value) (out quickjs.Value, err error) {
		if callRT == nil && vm != nil {
			callRT = vm.rt
		}
		if callRT == nil {
			return quickjs.Value{}, errors.New("codemode: nil QuickJS runtime")
		}
		owner := vm
		if owner == nil || owner.rt != callRT {
			owner = &VM{rt: callRT}
		}
		undefined := owner.undefinedValue()
		defer func() {
			if p := recover(); p != nil {
				out = undefined
				err = callRT.ThrowError("codemode: tool panic: %v", p)
			}
		}()
		return owner.callGo(tool, args)
	}
}

func (vm *VM) callGo(tool *goTool, args []quickjs.Value) (quickjs.Value, error) {
	in := make([]reflect.Value, 0, tool.typ.NumIn()+len(args))
	if tool.wantsRuntime {
		in = append(in, reflect.ValueOf(vm.rt))
	}
	for i := 0; i < tool.fixed; i++ {
		arg := vm.undefinedValue()
		if i < len(args) {
			arg = args[i]
		}
		dst, err := decodeGoArg(vm, arg, tool.typ.In(tool.firstArg+i), i)
		if err != nil {
			return vm.undefinedValue(), err
		}
		in = append(in, dst)
	}
	if tool.variadic {
		for i := tool.fixed; i < len(args); i++ {
			dst, err := decodeGoArg(vm, args[i], tool.rest, i)
			if err != nil {
				return vm.undefinedValue(), err
			}
			in = append(in, dst)
		}
	}

	results := tool.fn.Call(in)
	if tool.returnsError {
		last := results[len(results)-1]
		if !last.IsNil() {
			return vm.undefinedValue(), last.Interface().(error)
		}
		results = results[:len(results)-1]
	}
	switch len(results) {
	case 0:
		return vm.undefinedValue(), nil
	case 1:
		return vm.encodeGoResult(results[0])
	}
	values := make([]any, len(results))
	for i, result := range results {
		v, err := vm.encodeGoResult(result)
		if err != nil {
			return vm.undefinedValue(), err
		}
		values[i] = v
	}
	return vm.rt.NewArray(values...)
}

func decodeGoArg(vm *VM, arg quickjs.Value, typ reflect.Type, index int) (reflect.Value, error) {
	dst := reflect.New(typ)
	switch typ {
	case quickjsValueType:
		dst.Elem().Set(reflect.ValueOf(arg))
		return dst.Elem(), nil
	case codemodeValueType:
		dst.Elem().Set(reflect.ValueOf(vm.wrapValue(arg)))
		return dst.Elem(), nil
	}
	// goja supplies the Go zero value for nullish arguments to ordinary
	// typed parameters. QuickJS instead stringifies/number-converts them
	// ("undefined", "null", NaN), which changes existing tools such as
	// tools.ask(). Keep raw handles above so they still see nullish values.
	if arg.IsNullish() {
		return reflect.Zero(typ), nil
	}
	if err := arg.Decode(dst.Interface()); err != nil {
		return reflect.Value{}, vm.rt.ThrowTypeError("argument %d: %s", index+1, err)
	}
	return dst.Elem(), nil
}

func (vm *VM) encodeGoResult(result reflect.Value) (quickjs.Value, error) {
	if !result.IsValid() {
		return vm.undefinedValue(), nil
	}
	if result.Type() == quickjsValueType {
		v := result.Interface().(quickjs.Value)
		if isZeroQuick(v) {
			return vm.undefinedValue(), nil
		}
		return v, nil
	}
	if result.Type() == codemodeValueType || result.Type() == codemodeObjectPtrType {
		raw, err := vm.raw(result.Interface())
		if err != nil {
			return vm.undefinedValue(), vm.rt.ThrowTypeError("%s", err)
		}
		return vm.rt.Encode(raw)
	}
	if result.Kind() == reflect.Slice && result.Type().Elem().Kind() == reflect.Uint8 {
		if result.IsNil() {
			return vm.rt.Encode(nil)
		}
		return vm.rt.NewBytes(result.Bytes()), nil
	}
	if (result.Kind() == reflect.Pointer || result.Kind() == reflect.Interface || result.Kind() == reflect.Map || result.Kind() == reflect.Slice) && result.IsNil() {
		return vm.rt.Encode(nil)
	}
	return vm.rt.Encode(result.Interface())
}
