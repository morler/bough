---
id: 7
title: 重写 mcp 的 tools.mcp 绑定到 moejs 适配层
status: open
priority: medium
labels:
    - feature
    - moejs
relations:
    blocks:
        - 9
        - 1
    depends-on:
        - 5
created: "2026-12-27"
updated: "2026-12-27"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

将 `go/plugins/mcp/bind.go` 的 `tools.mcp` 挂载与热更新改为 moejs 适配层接口。

## 范围

- `bindCodeMode`、`addStub`、`h.onBind` 重写，保留 `tools.mcp.search/describe/call/servers` 与 `tools.mcp.<server>.<tool>` stub。
- 确保 `plain()` 的 JSON 往返值在 moejs 下类型正确（value/ok 等字段名不变）。
- 工具名非合法标识符时同时保留原名字段。

## 排除

不改 MCP host/协议/搜索逻辑。

## 验收

- `go test -race ./plugins/mcp` 通过；`tools.mcp.*` 调用与 stub 热更新在 code-mode 中可用。
