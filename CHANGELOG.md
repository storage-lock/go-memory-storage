# Changelog

## v0.1.3
_发布日期：2027-01-01_

- feat: 实现可选接口 `storage.HealthCheckable`（`Health(ctx) error`），供 HTTP 服务的
  `/health` 做真实存储级探活（P1-4）。内存存储无外部依赖：检查 ctx 已取消、内部 map 未被破坏即返回 nil。

## v0.1.2
_发布日期：2026-12-30_

- build: 依赖对齐到 go-storage v0.2.0 / go-storage-lock v0.3.8

## v0.1.1
_发布日期：2026-12-30_

- chore: 依赖 go-storage v0.1.1 / go-storage-lock v0.3.2（抽象层契约收口）
- ci: Go 版本改为读 go.mod（此前固定 1.19，与 1.23 要求不符导致构建失败）
- docs: 按 git 历史补 CHANGELOG


## v0.1.0
_发布日期：2026-11-18_

- feat: 实现 CompareAndSwapBatch，支持跨 key 全有全无

## v0.0.2
_发布日期：2026-10-24_

- build: require published go-events v0.0.5

## v0.0.1
_发布日期：2026-10-12_

- build: 依赖改为已发布版本，移除本地 replace
