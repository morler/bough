---
id: 15
title: 在 go-quickjs 上重写 codemode 运行时（VM/作用域/工具/中断/Promise/display）
status: closed
priority: high
labels:
    - feature
    - go-quickjs
relations:
    blocks:
        - 13
        - 16
        - 17
    depends-on:
        - 14
created: "2026-12-28"
updated: "2026-12-30"
closed: "2026-12-30"
change: mwzypvoqxokrlwulsuskorposrkmlqln
---

## 目标

用 go-quickjs 重写 `go/plugins/codemode/codemode.go` 与 `native.go`，保持对外 Go API（CodeMode/VM/Object/Value/HostFunc/StepTimeout 等）不变，使其他插件无需改动。

## 范围

- VM 创建：quickjs.New(...) + Options；用 WithMaxCallDepth（默认 8192，可设 10000）/WithStackSize 替代 SetMaxCallStackSize(10000)；确认溢出为可恢复的 RangeError；评估 WithMemoryLimit（默认不限，先不启用或记录）。
- 作用域隔离：`(function(__src){ return eval(__src) })` 用 Eval 返回 function Value + IsFunction() + Call；核对直接 eval、var 与 let/const 重声明语义与现有测试的差异。
- 全局/对象：NewObject；SetGlobal（rt.Set）；DeleteGlobal（Eval("delete globalThis.X")）；Object.Set/Get/Delete（Delete 同走 Eval）；EvalFile（rt.EvalFile(name, src)，文件名需出现在语法错误/栈中）；FromGo（Encode/Set）；Export（Decode(&any)，记录 []byte -> number 数组、*big.Int 无特判、JS bigint -> string 等差异）；IsUndefined/IsCallable/Object（Kind()）。
- 处理零 quickjs.Value 是 number 0 而非 undefined 的陷阱：建立显式 undefined 约定（例如 VM 持有 undefined Value），保持 Value 零值对外仍为 undefined 的语义。
- console.log：改为可接收多参数（func(...any) 或 HostFunc 包装）；display 重写：不再有 ClassName()，用 Kind()+String()/Decode 判 Error/RegExp/Date/Function/Promise；[]byte/BigInt/循环引用/Map/Symbol 的输出与 runtime_failures_test.go 期望对齐。
- RegisterTool：利用 go-quickjs 反射绑定任意 func（尾随 error 转 JS 异常、坏参抛 TypeError、variadic/多返回）；确认嵌套 map 命名空间（todo/lsp/scratch/orb）与 mcp 的 plain() JSON 值；HostFunc 改 Throw/ThrowTypeError 等返回 error（不再 panic with value）。
- panic 策略：go-quickjs 中 Go func panic 会摧毁 Runtime（ErrClosed）。在 HostFunc/RegisterTool 包装层 recover 并转成错误返回，禁止 panic 逃逸；若仍逃逸，在实现前确认并记录 VM 失效/重建策略（推荐全捕获）。
- 中断/超时：重写 RunCtx/Interrupt/RunHook 为 context 驱动（EvalContext/CallContext/AbortOn）；Interrupt() 用 per-run cancel 通道实现；自定义 reason 文案由 codemode 层映射，保持 `codemode: timeout after ...` / `cancelled` 等模型与 e2e 可见文本；中断后 VM 可复用；处理 ClearInterrupt 的兼容/移除（保持 loop 的 interrupter 接口兼容）；Pause/Park 与计时器/互斥锁释放重新对接。
- Promise：exportPromise/State()/Result() 改为 Kind + Await（注意 Await 不能在脚本运行中调用）；OnUnhandledRejection（只追加）替换 SetPromiseRejectionTracker 的增删模型；保持 `uncaught (in promise) ...` / `unhandled promise rejection: ...` 文案。
- 保留 StepTimeout()/BOUGH_CODEMODE_TIMEOUT、重入锁 mu/owner/gid()、嵌套 Run 输出/ctx 恢复、RunContext()。
- 更新 codemode_test.go、runtime_failures_test.go、promise_test.go、native_test.go、steptimeout_test.go。

## 排除

不改 initjs/mcp 业务逻辑（见 #17）；不启用 JIT；不引入 module loader。

## 验收

- go test -race ./plugins/codemode ./plugins/loop ./plugins/workers ./plugins/ask ./plugins/tools ./plugins/hooks 通过。
- 行为：无限循环超时/取消、中断后复用、嵌套 Run、Park、坏参数、host panic（不杀会话）、Promise rejection、nodeHint、深递归、console 输出与之前等价或明确记录修正。
- go vet ./... 干净。

## Note 2026-12-30

codemode 已切换为 go-quickjs 解释器，保留 Go API。递归上限 8192，未启用 JIT 或内存上限。零 Value 表示 undefined；FromGo 的 []byte 按 QuickJS 转为数字数组，普通工具直接返回 []byte 时仍显示为文本；BigInt 采用 QuickJS 解码表示。宿主普通 panic 可捕获且 VM 可复用；上游引擎自身不可恢复的故障会关闭 runtime，不自动重放工具注册或用户 JS。Park 时保持工具注册与 init.js 热载入，拒绝第二个交互脚本进入。#16 继续处理错误展示，#17 继续处理 initjs/mcp。
