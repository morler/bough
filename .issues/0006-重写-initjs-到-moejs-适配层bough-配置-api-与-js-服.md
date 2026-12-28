---
id: 6
title: 重写 initjs 到 moejs 适配层（bough.* 配置 API 与 JS 服务回调）
status: wontfix
priority: high
labels:
    - feature
    - moejs
relations:
    blocks:
        - 9
        - 1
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

在 #5 的适配层之上重写 `go/plugins/initjs/initjs.go`，使用 moejs 实现同一个 `bough.*` 配置 API 与 JS provider/cognition/projection 回调。

## 范围

- 用 `NativeFunc`/返回 error 替代 `panic(vm.ToValue(...))` 抛异常；保留 typo 中止 init 文件并成为 notice/Apply 错误的语义。
- 重写 `setup/tool/command/provider/cognition/session/project` 的参数校验与类型导出（bool/string/map/[]any）。
- 重写 `runFile`（带文件名执行、30s 超时、取消/中断）、`mount` 的加载与卸载（删除全局 `bough`）、`jsProvider`/`jsCognition`/`jsProjection` 的 `Call`。
- 更新 `initjs_test.go` 及引用它的 loop/serve 测试。

## 排除

不改 bough.setup 的配置语义和主题/keymap 校验逻辑。

## 验收

- `go test -race ./plugins/initjs ./plugins/loop` 及 init.js 相关 e2e/teatest 通过。
- 语法错误提示包含 `init.js` 与位置；setup/tool/command/provider/session/project 行为与现有一致。

## Closed
引擎选型已改为 go-quickjs，计划见 #13；本 issue 对应 moejs 迁移方案，整体放弃。

## Note 2026-12-28

已由 #13（goja -> go-quickjs）取代。
