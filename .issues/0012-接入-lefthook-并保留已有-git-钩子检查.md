---
id: 12
title: 接入 Lefthook 并保留已有 Git 钩子检查
status: closed
priority: medium
labels:
    - tooling
created: "2026-12-27"
updated: "2026-12-27"
closed: "2026-12-27"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 背景

仓库已有暂存内容和提交消息的 Git 钩子，需要通过 Lefthook 统一安装和手动检查。

## 验收

- `./.githooks/install` 可迁移旧的仓库钩子配置，`lefthook check-install` 通过。
- 保留现有暂存检查与提交消息校验；提供全量格式检查和推送前 Go race 测试。

## 实现与涉及文件

- `lefthook.yml` 复用现有检查，并接入 Go race 套件。
- `.githooks/install` 和贡献者文档说明安装和手动检查方式。

## 验证

在仓库根目录执行 `lefthook validate`、`lefthook check-install`、`lefthook run pre-commit --all-files` 和 `lefthook run pre-push --force`。
