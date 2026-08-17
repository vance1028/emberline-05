# 额济纳旗绿色微电网储能运维工单协同平台

一个自包含的 Go 后端，为储能电池舱、构网型变流器、巡检工单、维修台账与备品备件
提供协同管理。服务覆盖 HTTP 接入、应用编排、领域状态机、JSON 快照持久化与后台
调度任务，并实现了关联状态流、并发边界、幂等与失败恢复。

## 角色与流程

- **巡检员**：按日计划领取巡检工单，发现电池舱温度/内阻/绝缘异常时发起告警工单。
- **运维班长**：按告警等级在十分钟内指派维修工程师并锁定停电窗口。
- **维修工程师**：凭工单申领备件，完成消缺后上传双人复核记录并申请验收。
- **备件库管员**：备件低于安全库存时由后台任务自动触发补货。

## 关键规则实现

- 高危告警 20 分钟到场 SLA，由后台任务监测并在超时后标记升级。
- 同一电池舱不得同时被巡检与维修占用（舱位独占锁）。
- 同一备件不得被两个工单并发领用（备件独占锁）。
- 停电检修须在批复窗口内完成，窗口结束前 15 分钟自动回退到上一节点。
- 验收不通过一律退回维修，保留原工单与已领备件。
- 派单/领用并发冲突时按告警等级与工单创建时间裁决，高优先级可抢占，后到请求被拒绝。
- 维修中途断电或人员变更时，未完成步骤回滚到 assigned，由班长重新指派并延续原工单，
  保留舱位与备件，避免重复派单与备件重复出库。
- 写操作支持 Idempotency-Key 请求头，重复提交返回首次结果。

## 目录结构

```
cmd/server/main.go          程序入口，组装 store/app/scheduler/http
internal/config             环境变量配置
internal/domain             领域模型、工单状态机、冲突裁决与 SLA
internal/store              JSON 快照持久化、互斥与幂等缓存
internal/app                应用编排、并发边界、抢占与失败恢复
internal/httpapi            REST 路由与处理器（Go 1.22+ ServeMux）
internal/scheduler          SLA/停电窗口/安全库存后台任务
```

生产包 7 个、生产 Go 文件 10 个、测试文件 5 个、有效测试函数 28 个。

## 运行

默认监听端口 53993，数据快照写入 data/ess-ops.json（可由环境变量覆盖）。

```bash
go run ./cmd/server
# 或构建后运行
go build -o ess-ops ./cmd/server && ./ess-ops
```

环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| ESS_HTTP_ADDR | :53993 | 监听地址 |
| ESS_DATA_FILE | data/ess-ops.json | 快照文件路径 |
| ESS_SLA_INTERVAL | 5s | SLA/停电窗口巡检周期 |
| ESS_STOCK_INTERVAL | 10s | 安全库存巡检周期 |

## 主要接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/cabins | 新建电池舱 |
| GET  | /api/cabins | 列出电池舱 |
| POST | /api/converters | 新建构网型变流器 |
| POST | /api/parts | 新建备件（含安全库存） |
| GET  | /api/parts/{id} | 查询备件 |
| POST | /api/parts/{id}/replenish | 手动补货 |
| POST | /api/workorders/inspection | 创建巡检工单 |
| POST | /api/workorders/alarm | 发起告警工单 |
| POST | /api/workorders/{id}/start-inspection | 领取并开始巡检 |
| POST | /api/workorders/{id}/complete-inspection | 完成巡检 |
| POST | /api/workorders/{id}/dispatch | 班长派单/改派（含停电窗口） |
| POST | /api/workorders/{id}/start-repair | 申领备件并开始维修 |
| POST | /api/workorders/{id}/complete-repair | 上传双人复核并申请验收 |
| POST | /api/workorders/{id}/accept | 验收通过 |
| POST | /api/workorders/{id}/reject | 验收退回 |
| POST | /api/workorders/{id}/rollback | 断电/人员变更回滚 |
| POST | /api/workorders/{id}/cancel | 取消工单 |
| GET  | /api/workorders?type=repair | 列出工单 |
| GET  | /api/workorders/{id} | 查询工单 |
| GET  | /healthz | 健康检查 |

## 测试

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```

测试覆盖正常路径、错误路径、状态迁移、并发与回滚以及失败恢复，且不依赖任何运行中的
外部服务（持久化测试使用 t.TempDir() 的临时文件，其余为内存态）。

## Docker

构建镜像（支持 amd64 与 arm64）：

```bash
docker build -t ess-ops:1.0.0 .
docker run --rm -p 53993:53993 ess-ops:1.0.0
```

多架构构建：

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t ess-ops:1.0.0 --load .
```

健康检查：

```bash
curl http://localhost:53993/healthz
```
