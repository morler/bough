---
id: 19
title: 更新文档与运行时说明（goja -> go-quickjs）
status: open
priority: low
labels:
    - docs
    - go-quickjs
relations:
    blocks:
        - 13
    depends-on:
        - 18
        - 16
created: "2026-12-28"
updated: "2026-12-28"
---

## 目标

更新文档和代码注释，反映 JS 引擎切换为 go-quickjs 及新的运行时约束。

## 范围

- AGENTS.md:23,28、README.md 依赖/运行时说明、go/README.md:178、go/docs/PLUGINS.md:149-151、go/docs/unreal-engine.md:2020,2428、go/plugins/loop/loop.go:492 及 codemode 包注释中的 goja 表述。
- 记录限制：go-quickjs 纯 Go 无 cgo；无 Interrupt(reason)（codemode 层提供超时/取消文案）；无 Delete/无包级 Undefined()（VM 层约定）；WithMaxCallDepth 默认 8192；WithMemoryLimit 是否启用；不启用 -tags quickjs_jit；无 Node API/事件循环/module loader；编译阶段不受 ctx 限制。
- THIRD_PARTY_NOTICES.md 与许可证说明（若 #14 未全部完成）。
- 迁移说明/CHANGELOG（若仓库有约定）。

## 排除

不写营销式性能对比；不改无关文档。

## 验收

- rg -n goja 仅剩历史记录/第三方通知允许项；文档约束与实现一致。
