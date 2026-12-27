---
id: 3
title: moejs 编码模式适配层可行性 spike（隔离验证）
status: wontfix
priority: high
labels:
    - feature
    - moejs
relations:
    depends-on:
        - 2
created: "2026-12-27"
updated: "2026-12-27"
closed: "2026-12-27"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

在隔离分支/包中验证 moejs 能否满足 codemode 现有契约；先不修改 initjs/mcp。

## 范围

- 引入 moejs 依赖（隔离模块或临时 replace 均可）并写最小适配器：New/RunCtx/RunHook/RegisterTool/Call/Interrupt/Pause/Park 语义。
- 重点验证：
  1. `eval` 块级作用域与 completion value（`(function(__src){return eval(__src)})` 等价实现）。
  2. 反射工具适配器：任意 Go 函数、尾随 error、参数强转、坏参数不 panic、host panic 转 error、嵌套 map 命名空间。
  3. 超时/ctx 取消中断死循环 + VM 复用；嵌套 Run、Pause/Park 与跨 goroutine 注册工具。
  4. Promise rejection tracker、顶层 rejected Promise、微任务排空时机。
  5. `ToGo`/`AppendJSON` 与 display 输出（map[string]int、[]string、struct、[]byte、Error、RegExp、Promise、循环引用）。
  6. `*SyntaxError` 行列与多行 caret。
  7. 默认冻结内建与 `Runtime` 创建成本（serve watcher/dry-run/replay 多实例场景）。
- 记录 moejs 版本/commit、API 缺口与绕过方案。

## 排除

不改 initjs/mcp/production 行；不做完整测试套件。

## 验收

- 输出一份可行性结论与缺口清单（含实测证据）；若存在硬阻塞，在返回前停止并汇报。
- 若通过，给出适配层的最小 API 草案供接口收敛任务使用。

## Closed
用户决定直接替换，跳过隔离 spike，直接在 codemode 上实施
