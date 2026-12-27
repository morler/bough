---
id: 11
title: 更新文档与运行时说明（goja -> moejs）
status: open
priority: low
labels:
    - docs
    - moejs
relations:
    blocks:
        - 1
    depends-on:
        - 9
        - 8
created: "2026-12-27"
updated: "2026-12-27"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

更新文档与运行时说明，反映引擎切换及约束。

## 范围

- `go/README.md`、`go/docs/PLUGINS.md`、`go/docs/clm-engine.md`（如提及 goja）、根 `README.md`、`AGENTS.md` 中关于 goja / JS 运行时的描述。
- `go/plugins/loop/loop.go` 系统提示（若 #8 调整）、`native.go` 工具描述。
- 记录限制：MaxCallDepth=4096、无 console 内建（bough 自装）、默认冻结内建、不提供 Node API/事件循环、超时与中断行为。
- 迁移说明/变更记录（如仓库有 CHANGELOG 或 docs 约定）。

## 排除

不写营销式性能对比；不修改无关文档。

## 验收

- 文档中不再把 goja 作为当前运行时；约束与实现一致；`rg -n goja` 仅剩历史/第三方通知允许项。
