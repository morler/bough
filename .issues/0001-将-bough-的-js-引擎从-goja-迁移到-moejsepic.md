---
id: 1
title: 将 bough 的 JS 引擎从 goja 迁移到 moejs（EPIC）
status: wontfix
priority: high
labels:
    - feature
    - moejs
relations:
    depends-on:
        - 4
        - 5
        - 6
        - 7
        - 8
        - 9
        - 10
        - 11
    related-to:
        - 13
created: "2026-12-27"
updated: "2026-12-28"
closed: "2026-12-28"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 背景与决策

bough 的 code-mode 运行时目前绑定 goja。用户决定**直接替换为 moejs**（`github.com/MoeForge/moejs`），不再做 goja 行为基线、差分测试或隔离 spike；直接按现有测试与门禁验收。

直接 import goja 的只有 4 个文件（codemode.go、initjs.go、mcp/bind.go、codemode_test.go），其余插件通过纯 Go 接口接入，不需要改动。

## 匹配点

- 跨 goroutine `Interrupt`/`ClearInterrupt` 语义与 goja 相同；单 goroutine 独占 Runtime；bough 的 `mu`/`owner`/`gid()`/`Park` 模型可保留。
- `SetPromiseRejectionTracker`、`PromiseResult`、外层调用返回前自动排空微任务。
- 裸 Runtime 无 console/timers/require/fetch，天然符合“不是 Node、同步、无事件循环”的产品契约。
- 结构化 `*moejs.SyntaxError{File,Line,Column}`；可选 `MemoryLimit`；纯 Go 无 cgo。

## 主要差距与风险

- `FromGo` 不接受普通 Go 函数，只接受 `NativeFunc`；需要反射适配器（参数强转、尾随 error 转异常、递归转换嵌套 map 命名空间 `todo/lsp/scratch/orb`）。
- `WithVM(func(*goja.Runtime,*goja.Object))` 与 `Call(goja.Callable)` 暴露了引擎类型给 initjs/mcp/main.go。
- `SetMaxCallStackSize(10000)` 无对应项，moejs 固定 `engine.MaxCallDepth = 4096`。
- 错误文本假设：`Line L:C`、`*goja.StackOverflowError`、`GoError: `、`(native)` 栈帧。
- 默认冻结内建（SES lockdown）；`MutableIntrinsics: true` 创建成本约 25×。
- moejs 目前 `v0.2.0-alpha.7`，API 可能变动；Apache-2.0，需补充 THIRD_PARTY_NOTICES（ICU/CLDR/V8 移植代码）。

## 范围

包含：依赖引入、接口收敛、codemode 重写、initjs、mcp 绑定、错误/展示、全量验证、文档。

不包含：goja 基线/差分测试、隔离 spike、长期双引擎并存、在 bough 中安装 moejs 的 `eventloop`/`node`/`webapi` 包、JIT 启用评估（如需要另开 issue）。

## 验收标准

- 现有 codemode/initjs/mcp/loop/workers/ask/hooks 相关测试在 moejs 上通过，含 `go test -race -parallel 4 ./...`。
- 无限循环超时/取消、嵌套 Run/Park、嵌套工具 map 注册、坏参数类型、host panic、Promise rejection、console.log 展示、SyntaxError 行号 caret、nodeHint 行为正确。
- `gofmt`、`go vet ./...`、交叉编译（至少 linux/amd64、linux/arm64、windows/amd64）干净；`THIRD_PARTY_NOTICES.md` 补齐。
- 文档更新完成，`goja` 依赖已移除或标记弃用。

## 执行顺序

依赖引入(#10) + 接口收敛(#4) -> codemode 重写(#5) -> initjs(#6) / mcp(#7) / 错误展示(#8) -> 全量验证(#9) -> 文档(#11)。
（原 #2 基线差分、#3 隔离 spike 已按用户决定关闭为 wontfix。）

## Closed
引擎选型已改为 go-quickjs，计划见 #13；本 issue 对应 moejs 迁移方案，整体放弃。

## Note 2026-12-28

已由 #13（goja -> go-quickjs）取代。
