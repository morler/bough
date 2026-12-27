---
id: 4
title: 将 codemode 对外接口收敛为引擎无关 API
status: closed
priority: high
labels:
    - feature
    - moejs
relations:
    blocks:
        - 1
        - 5
created: "2026-12-27"
updated: "2026-12-27"
closed: "2026-12-27"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

把 codemode 暴露给其他包的 `WithVM(func(*goja.Runtime,*goja.Object))` 与 `Call(goja.Callable, ...)` 收敛为引擎无关或适配层自有的接口，避免各插件继续依赖具体 JS 引擎类型。

## 范围

- 设计并实现引擎无关扩展点（例如 `RegisterNamespace(name, map[string]any)` / `DefineGlobal` / `EvalFile` / `Call(fn any, args...any)` 等）。
- 改造消费方：`go/plugins/initjs/initjs.go`（vmHost 接口）、`go/plugins/mcp/bind.go`（vmAccess）、`go/cmd/bough/main.go:714-722`（热重载匿名接口）。
- 更新 `codemode` 公共方法签名与文档注释；同步修改测试。

## 排除

不修改功能语义（除非接口收敛需要，需在 issue 中记录）。

## 验收

- 除 `codemode` 包外，不再出现 `*goja.Runtime`/`*goja.Object`/`goja.Callable` 类型。
- `go test -race ./plugins/codemode ./plugins/initjs ./plugins/mcp ./cmd/bough` 通过。
