---
id: 20
title: 稳定 /api/hooks 插件顺序与 ETag
status: closed
priority: medium
labels:
    - bug
created: "2026-12-30"
updated: "2026-12-30"
closed: "2026-12-30"
change: ystnvrvwwvptvuzvtsrnmuxwxssvmnwv
---

同一插件的安装条目可共享 ID 和路径，不稳定排序导致未变化的清单生成不同 ETag。用隔离 HOME 和重复排序键的清单回归测试验证 304。
