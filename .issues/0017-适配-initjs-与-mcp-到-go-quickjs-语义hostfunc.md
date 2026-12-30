---
id: 17
title: 适配 initjs 与 mcp 到 go-quickjs 语义（HostFunc 错误、EvalFile 超时、DeleteGlobal）
status: closed
priority: medium
labels:
    - feature
    - go-quickjs
relations:
    blocks:
        - 13
        - 18
    depends-on:
        - 15
created: "2026-12-28"
updated: "2026-12-30"
closed: "2026-12-30"
change: trtwvylzkzrvumkwuwrwvvupurvxnpts
---

## 目标

确认并修正 go/plugins/initjs 与 go/plugins/mcp 在 codemode 新引擎实现下的行为，保持 bough.* 配置 API 和 tools.mcp.* 不变。

## 范围

- initjs.go：HostFunc 错误返回语义（原实现 panic(vm.ToValue(err.Error())) 抛 JS 字符串，init 脚本 catch 依赖？）改为 rt.Throw/ThrowTypeError 等价；核对 bough.setup/tool/command/provider/cognition/session/project 的 Export() 类型断言（map[string]any/string/bool）在新 Decode 下的类型。
- initjs.go:645-655 runFile：vm.Interrupt("init-js: timeout...")/ClearInterrupt 改为 context 超时（或 VM 提供 EvalFileContext/run-with-timeout API）；语法错误需包含 init.js 文件名与位置。
- initjs.go mount/unmount：DeleteGlobal("bough") 在 go-quickjs 无 Delete API；按 #15 的约定验证卸载路径。
- mcp/bind.go：WithVM/Set/HostFunc/嵌套对象/plain() JSON 值字段名（value/ok）在新引擎下的类型与行为；stub 热更新路径。
- 更新 initjs_test.go、mcp/host_test.go、loop/mcphooksinitjs_hooks_test.go 等。

## 排除

不改配置语义与 MCP 协议/搜索逻辑。

## 验收

- go test -race ./plugins/initjs ./plugins/mcp ./plugins/loop ./plugins/hooks 通过；init.js 相关 e2e/teatest 通过；tools.mcp.* 调用与 stub 热更新可用。
