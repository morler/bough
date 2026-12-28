---
id: 8
title: 对齐 moejs 下的错误清洗、UI/serve 展示与系统提示
status: wontfix
priority: medium
labels:
    - feature
    - moejs
relations:
    blocks:
        - 1
        - 9
        - 11
    depends-on:
        - 5
    related-to:
        - 13
created: "2026-12-27"
updated: "2026-12-28"
closed: "2026-12-28"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

统一 moejs 下的错误清洗、UI/serve 展示与系统提示，避免沿用 goja 专属文本假设。

## 范围

- `go/plugins/ui/blocks.go:158-166`、`go/internal/serve/children.go:687-696` 的错误剥离：按 moejs 实际输出保留/简化（GoError 前缀、native 栈帧是否还会出现）。
- `withSource` 改为基于 `*moejs.SyntaxError` 结构化字段；确认非 ASCII 行的 caret 列对齐。
- `cleanErr`、`nodeHint` 与 `ReferenceError: X is not defined` 文本按 moejs 实际行为调整。
- `go/plugins/loop/loop.go` 系统提示与 `go/plugins/codemode/native.go` 描述：核对“无 async/await/Promise 语法错误”的表述是否需收紧。
- 同步更新 `ui/blocks_test.go`、`serve/children_test.go`、`runtime_failures_test.go` 等断言。

## 排除

不改变 UI 布局/样式和模型可见的错误语义（除明确记录的修正）。

## 验收

- 相关单测与 teatest/golden 通过；无残留 goja 专属错误格式被误删或泄漏。

## Closed
引擎选型已改为 go-quickjs，计划见 #13；本 issue 对应 moejs 迁移方案，整体放弃。

## Note 2026-12-28

已由 #13（goja -> go-quickjs）取代。
