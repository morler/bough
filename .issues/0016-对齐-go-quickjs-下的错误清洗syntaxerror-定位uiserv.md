---
id: 16
title: 对齐 go-quickjs 下的错误清洗、SyntaxError 定位、UI/serve 展示与系统提示
status: closed
priority: medium
labels:
    - feature
    - go-quickjs
relations:
    blocks:
        - 13
        - 18
        - 19
    depends-on:
        - 15
created: "2026-12-28"
updated: "2026-12-30"
closed: "2026-12-30"
change: wwronwoktpyszuzpkmylqtszkorksowt
---

## 目标

去掉 goja 专属错误文本假设，按 go-quickjs 实际输出调整错误清洗、展示和模型可见提示。

## 范围

- withSource/syntaxAt（codemode.go:106-137）：改用 errors.As(*quickjs.SyntaxError) + Position() 行列，删除 Line L:C 正则；核对 caret 列对齐（含多字节/非 ASCII 行）。
- cleanErr/nodeHint（codemode.go:61-104）：移除 nativeFrame（go-quickjs 无 (native) Go 栈尾）与 *goja.StackOverflowError，改 *quickjs.Error RangeError；核对 ReferenceError/require is not defined 文本与 nodeHint 映射；GoError: 前缀若不再出现则清理或保留兼容。
- go/plugins/ui/blocks.go:158-166（nativeRe/goErrRe）与 go/internal/serve/children.go:687-696（failReason）：按新错误形态调整或精简；同步 ui/blocks_test.go、serve/children_test.go。
- 超时/取消错误文本：确保 `codemode: timeout after ...`、`cancelled` 等模型可见文本与 vtreal/e2e 断言（go/internal/vtreal/replay_codemodeinfinitelooptimeout_test.go:102,112）一致。
- 系统提示与工具描述：go/plugins/loop/loop.go:246-282 中“async/await/Promise 是语法错误、无 Node/事件循环”表述按 go-quickjs 核对（顶层 await 在经典脚本仍是 SyntaxError；async 函数可用但无事件循环）；go/plugins/codemode/native.go 描述与 loop_test.go:409-418 同步。
- 更新 runtime_failures_test.go、codemode_test.go、loop/codemode_runtime_test.go 的文本断言（保留语义，不弱化）。

## 排除

不改 UI 布局/样式；不改模型可见语义（除明确修正并记录）。

## 验收

- 相关单测、teatest/golden、vtreal 相关测试通过；无 goja 专属正则残留；SyntaxError 展示带行号与 caret。
