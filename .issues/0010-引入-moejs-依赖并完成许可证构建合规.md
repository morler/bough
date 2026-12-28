---
id: 10
title: 引入 moejs 依赖并完成许可证/构建合规
status: wontfix
priority: medium
labels:
    - feature
    - moejs
relations:
    blocks:
        - 1
        - 9
    related-to:
        - 13
created: "2026-12-27"
updated: "2026-12-28"
closed: "2026-12-28"
change: lwmwtnrvllrpsqowysppkoxzwnxkxntp
---

## 目标

完成 moejs 依赖引入与分发合规。

## 范围

- `go/go.mod`/`go.sum`：添加 `github.com/MoeForge/moejs`（及 `moego` 间接依赖），移除 `github.com/dop251/goja`（确认无其他引用后）。
- 纯 Go 确认：默认构建无 cgo；确认 `CGO_ENABLED=0` 可构建；记录 `moego` 的 amd64/arm64 SIMD 汇编与 `-tags purego` 选项；不启用 `-tags moejs_jit`（除非单独评估）。
- 更新 `THIRD_PARTY_NOTICES.md` 与 `go/README.md` / 根 README 的依赖说明：Apache-2.0、moego、ICU/CLDR/V8 移植代码的第三方通知；按仓库既有“重新生成 Go 部分”的方式补齐。
- 检查 `.github`/CI 是否受新依赖影响（cross job、Windows、vet）。

## 排除

不引入 eventloop/node/webapi 模块；不做 JIT 评估（如需另开 issue）。

## 验收

- `go mod tidy` 后干净；许可证通知含 moejs 及其 THIRD_PARTY_NOTICES 摘要；交叉编译/CI 构建配置无遗漏。

## Closed
引擎选型已改为 go-quickjs，计划见 #13；本 issue 对应 moejs 迁移方案，整体放弃。

## Note 2026-12-28

已由 #13（goja -> go-quickjs）取代。
