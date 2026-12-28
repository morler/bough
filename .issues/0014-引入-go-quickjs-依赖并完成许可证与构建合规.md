---
id: 14
title: 引入 go-quickjs 依赖并完成许可证与构建合规
status: open
priority: medium
labels:
    - feature
    - go-quickjs
relations:
    blocks:
        - 13
        - 15
        - 18
created: "2026-12-28"
updated: "2026-12-28"
---

## 目标

把 JS 引擎依赖从 goja 换成 github.com/go-quickjs/go-quickjs，并保证纯 Go / CGO_ENABLED=0 交叉编译与分发合规。

## 范围

- `go/go.mod`/`go/go.sum`：添加 `github.com/go-quickjs/go-quickjs`（pin 到明确版本/伪版本；候选 v0.50.1 或评估最新 HEAD）；传递依赖 go-intl、x/sys、x/term、klauspost/compress；确认无其他引用后移除 `github.com/dop251/goja`。
- 纯 Go 验证：默认构建无 cgo；`CGO_ENABLED=0` 构建 linux/darwin/windows × amd64/arm64 与 go vet 通过（CI cross job 不应需要改动）。
- 确认不启用 `-tags quickjs_jit` / WithJIT()。
- `THIRD_PARTY_NOTICES.md`：补 go-quickjs MIT 及其 NOTICE 条目（fdlibm/V8、Go、Node.js、Unicode、test262 等）；按仓库既有方式重新生成 Go 部分。
- 检查 .github/workflows 是否受新依赖影响；记录 Go 版本要求（go-quickjs 的 go.mod 为 go 1.25，bough 为 1.27）。

## 验收

- `go mod tidy` 后干净；`CGO_ENABLED=0 GOOS=... go build ./cmd/bough` 六目标通过；`go vet ./...` 干净；THIRD_PARTY_NOTICES 覆盖新增依赖。
