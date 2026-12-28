---
id: 5
title: 在 moejs 上重写 codemode 运行时（VM/工具/中断/Promise/展示）
status: wontfix
priority: high
labels:
    - feature
    - moejs
relations:
    blocks:
        - 1
        - 6
        - 7
        - 8
        - 9
    depends-on:
        - 4
    related-to:
        - 13
created: "2026-12-27"
updated: "2026-12-28"
closed: "2026-12-28"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

用 moejs 实现 `go/plugins/codemode` 的完整运行时代码，取代 goja，并满足既有 codemode 契约。

## 范围

- 替换 `go/plugins/codemode/codemode.go` 中的 VM 创建、工具注册、console、Run/RunCtx/RunHook/Call/WithVM（或新接口）、Pause/Park/Owned/Interrupt、display、promise 处理、错误清洗。
- 实现 Go 工具反射适配器：任意函数、尾随 error、参数类型强转、坏参数不 panic、host panic 转块错误、嵌套 map 命名空间（todo/lsp/scratch/orb）。
- 保留重入锁 `mu/owner/gid()`、嵌套 Run 的输出与 context 恢复、`StepTimeout()`/`BOUGH_CODEMODE_TIMEOUT`、`RunContext()`。
- 处理 `engine.MaxCallDepth=4096` 与现有 `SetMaxCallStackSize(10000)` 差异；更新 `cleanErr`（移除 `*goja.StackOverflowError`，保留 nodeHint 与 nativeFrame 清理）。
- 更新 `codemode_test.go`、`runtime_failures_test.go`、`native_test.go` 等 goja 相关测试。

## 排除

不改 initjs/mcp 业务逻辑（依赖 #4 已完成接口）；不安装 moejs eventloop/node/webapi；不做 goja 差分/基线。

## 验收

- `go test -race -parallel 4 ./plugins/codemode ./plugins/loop ./plugins/workers ./plugins/ask ./plugins/tools ./plugins/hooks` 通过。
- 无限循环超时/取消、Park 期间注册工具、坏参数、host panic、Promise rejection、nodeHint、深递归等行为正确。
- `go vet ./...` 干净。

## Closed
引擎选型已改为 go-quickjs，计划见 #13；本 issue 对应 moejs 迁移方案，整体放弃。

## Note 2026-12-28

已由 #13（goja -> go-quickjs）取代。
