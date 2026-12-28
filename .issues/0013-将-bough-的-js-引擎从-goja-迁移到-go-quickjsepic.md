---
id: 13
title: 将 bough 的 JS 引擎从 goja 迁移到 go-quickjs（EPIC）
status: open
priority: high
labels:
    - feature
    - go-quickjs
relations:
    depends-on:
        - 14
        - 15
        - 16
        - 17
        - 18
        - 19
    related-to:
        - 1
        - 5
        - 6
        - 7
        - 8
        - 9
        - 10
        - 11
created: "2026-12-28"
updated: "2026-12-28"
---

## 背景与决策

bough 的 code-mode 运行时目前绑定 goja（`go/go.mod:21`，唯一直接 import 的 Go 文件是 `go/plugins/codemode/codemode.go`；其余插件已通过 `codemode.VM/Object/Value/HostFunc` 引擎无关句柄接入）。用户决定把引擎从 goja 更换为 **go-quickjs**（`github.com/go-quickjs/go-quickjs`），放弃此前 moejs 迁移计划。

选型依据（已核实）：

- 纯 Go、无 cgo、无 C 工具链；`CGO_ENABLED=0` 下 linux/darwin/windows × amd64/arm64 交叉编译全部通过，CI cross job 与发布矩阵无需改动（AGENTS.md "No cgo" 约束继续成立）。
- 运行时契约探针通过：块级作用域 + 全局持久；反射绑定任意 Go 函数（尾随 error 转 JS 异常且 errors.Is 可追溯）；同步重入回调；Promise 微任务在 Eval 返回前自动 drain；未处理 rejection 回调；任意 goroutine context 取消后 VM 可复用；`*quickjs.SyntaxError.Position()` 行列定位。
- ES 覆盖（async/await、class、Proxy、BigInt、Symbol、Map/RegExp、可选链）满足并超出 bough 需求；无 Node/DOM/事件循环内建，符合"不是 Node"契约。
- 性能不是迁移主因：短脚本微基准与 goja 互有胜负，重回调循环约 2×。

## 主要差距与硬约束（已在探针/映射中确认）

1. **Go 函数 panic 会摧毁 Runtime**（go-quickjs embedding.md:249：之后所有调用 ErrClosed）。bough 现在靠 Run/Call 的 recover() 把工具 panic 转块错误并继续用同一 VM。必须在 HostFunc/RegisterTool 适配层 recover（禁止 panic 逃逸）；逃逸时明确失效并处理。
2. **无 Interrupt(reason) / ClearInterrupt**：只有 context 取消 / AbortOn(done)；引擎错误不携带自定义 reason，codemode 层要自造模型可见文案（`codemode: timeout after ...`、`cancelled`），保持 e2e 测试期望。
3. **无公开 Delete / Undefined()**：DeleteGlobal/Object.Delete 需走 Eval("delete globalThis.X")（或在 VM 层设计替代）；包级没有 undefined 常量，且零 quickjs.Value 是数字 0 而非 undefined，需要显式 undefined 约定。
4. **无 Export() 类型反射与 ClassName()**：Export() 改为 Decode(&any)；[]byte 变为 number 数组、*big.Int 无特判（按 struct 编码成 {}，JS bigint 解码为字符串）；display 分类改用 Kind() + String()/Decode；需要重写 display 并核对 console 输出测试。
5. **Promise**：无 State()/Result() 枚举；用 Value.Await(ctx) 或 settled 判定，注意 Await 不能在脚本运行中调用；未处理 rejection 只有 OnUnhandledRejection（只追加，无 Handle 移除语义）。
6. **错误文本**：*quickjs.SyntaxError 是 `quickjs: SyntaxError: ... (line L, column C)`，不是 Line L:C；无 (native) 栈尾、无 GoError: 前缀、无 *goja.StackOverflowError（栈溢出为 *quickjs.Error RangeError）。
7. **编译期不受 ctx 控制**：Compile/解析无法被取消（当前引擎解析输入来自模型，风险低但需记录）。
8. **版本风险**：go-quickjs v0.x、README 声明代码在快速重构且暂不接受 PR；需 pin 版本并关注 release。

## 范围

包含：依赖引入与许可证/构建合规；codemode 引擎层重写；错误清洗/展示/系统提示对齐；initjs/mcp 适配确认；全量验证；文档更新。

不包含：启用 -tags quickjs_jit/WithJIT（另评估）；引入 module loader / Node API / 事件循环；长期双引擎并存；保留 goja 基线差分测试。

## 验收标准

- gofmt、go vet ./...、go test -race -parallel 4 ./... 通过（tests/model/mbt 按 scripts/model-test.sh 单独验证）。
- CGO_ENABLED=0 交叉编译 linux/amd64、linux/arm64、darwin/amd64、darwin/arm64、windows/amd64、windows/arm64 通过。
- 行为回归：无限循环超时/ESC 取消、Pause/Park/ask、嵌套 Run/workers、工具 panic 不杀会话、Promise rejection、console.log 展示（struct/map/slice/[]byte/BigInt/循环引用）、SyntaxError 定位 caret、nodeHint、init.js mount/unmount、mcp stub 热更新。
- rg 'dop251/goja' go/ 无残留；THIRD_PARTY_NOTICES 包含 go-quickjs 及其 NOTICE 条目；文档不再把 goja 当当前运行时。

## 执行顺序

#14 依赖与合规 -> #15 codemode 核心重写 -> #16 错误/展示 与 #17 initjs/mcp 适配（可并行）-> #18 全量验证 -> #19 文档。
