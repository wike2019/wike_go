# 服务器监控

路径前缀 `/api/v1/monitor`，代码见 `server/controller/monitor.go`，指标、采集和告警逻辑见 `server/monitor/`，前端调用见 `web/src/api/monitor.ts`、类型见 `web/src/types/monitor.ts`。

服务按 `monitor.interval`（默认 15 秒，最小 5 秒）采集主机、进程、HTTP 请求、业务指标以及已接入的 Redis、MySQL、PostgreSQL、Milvus、Elasticsearch，数据写入内存环形缓冲（约最近 1 小时）和 TDengine（未启用时只保留内存数据）。`monitor.enabled` 为总开关，关闭后概览中 `enabled` 为 `false`，趋势查询返回「服务器监控未启用」。

告警规则按每次采集的数据评估：指标连续 `forSeconds` 秒满足条件后生成告警事件并发送邮件，恢复后自动解除并发送恢复通知。`/api/v1/monitor/alert-rules` 下的全部写接口仅超级管理员可用，普通账号即使被授权也返回 HTTP 403「告警规则决定通知的收件人，仅超级管理员可维护」。

## 指标清单

`GET /api/v1/monitor/metrics` 返回的指标共 159 个，趋势查询和告警规则只接受其中的 `key`。下表按分组汇总，完整名称和单位以接口返回为准。

| 分组 `group` | 指标 `key` | 多序列标签 `seriesTag` |
| --- | --- | --- |
| host | `cpu.usage`、`cpu.core_usage`、`cpu.load1`、`cpu.load5`、`cpu.load15`、`mem.used_pct`、`mem.used`、`mem.available`、`mem.swap_used_pct`、`disk.used_pct`、`disk.used`、`diskio.read_bps`、`diskio.write_bps`、`diskio.read_iops`、`diskio.write_iops`、`net.rx_bps`、`net.tx_bps`、`net.errors`、`sys.tcp_established`、`sys.tcp_time_wait`、`sys.tcp_close_wait`、`sys.tcp_listen`、`sys.uptime` | `cpu.core_usage` 为 `core`；`disk.*` 为 `mount`；`diskio.*` 为 `device`；`net.*` 为 `iface` |
| process | `proc.cpu`、`proc.rss`、`proc.heap`、`proc.goroutines`、`proc.threads`、`proc.fds`、`proc.gc_per_min`、`proc.gc_pause_ms` | 无 |
| http | `http.qps`、`http.avg_ms`、`http.p50`、`http.p95`、`http.p99`、`http.rate_4xx`、`http.rate_5xx`（全部请求汇总） | 无 |
| app | `app.online_users`、`app.meeting_rooms`、`app.meeting_peers`、`db.size`、`monitor.store_failures`、`monitor.dropped_points` | 无 |
| redis | `redis.up`、`redis.latency_ms`、`redis.used_memory`、`redis.mem_used_pct`、`redis.clients`、`redis.ops_per_sec`、`redis.hit_rate` 等 21 个 | 无 |
| mysql | `mysql.up`、`mysql.latency_ms`、`mysql.threads_connected`、`mysql.conn_used_pct`、`mysql.qps`、`mysql.tps`、`mysql.slow_per_sec` 等 25 个 | 无 |
| postgres | `postgres.up`、`postgres.latency_ms`、`postgres.connections`、`postgres.conn_used_pct`、`postgres.longest_xact`、`postgres.tps` 等 22 个 | 无 |
| milvus | `milvus.up`、`milvus.latency_ms`、`milvus.collections`、`milvus.search_qps`、`milvus.search_latency_ms` 等 20 个 | 无 |
| es | `es.up`、`es.latency_ms`、`es.status`（0 绿、1 黄、2 红）、`es.heap_used_pct`、`es.disk_used_pct` 等 27 个 | 无 |

`unit` 取值：`percent`（百分比，0–100）、`bytes`、`bytesPerSecond`、`perSecond`、`perMinute`、`ms`、`seconds`、`count`。`*.up` 可用时记为 100、不可用为 0，窗口平均值即可用率。

## 告警规则模型

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 规则ID |
| name | string | 规则名称 |
| metric | string | 指标 `key` |
| series | string | 只判断该序列（如 `/`、`eth0`）；为空时指标的每条序列分别判断 |
| operator | string | 比较方式：`>`、`>=`、`<`、`<=` |
| threshold | number | 阈值，单位与指标一致 |
| forSeconds | integer | 持续满足条件多少秒后触发 |
| severity | string | 级别：`info` 提示、`warning` 警告、`critical` 严重 |
| repeatMinutes | integer | 持续告警时重复通知的间隔（分钟），0 表示不重复 |
| receivers | string | 逗号分隔的收件邮箱；为空时发给填写了有效邮箱的已启用超级管理员 |
| enabled | boolean | 是否启用 |
| createdAt | string | 创建时间 |
| updatedAt | string | 更新时间 |

首次启动时会写入 CPU、内存、磁盘、HTTP 5xx、Redis/MySQL/PostgreSQL/Milvus/ES 可用性等默认规则；删除默认规则后不会重建。

### GET /api/v1/monitor/overview

- 简介：获取服务器监控概览
- 权限：登录 + API 授权

返回内存中最新一次采集的全部指标和各组件信息，不查询时序库。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/monitor/overview
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "enabled": true,
  "host": "app-server-01",
  "interval": 15,
  "time": 1790578800000,
  "info": {
    "hostname": "app-server-01",
    "os": "linux",
    "platform": "ubuntu",
    "platformVersion": "24.04",
    "kernelVersion": "6.8.0-45-generic",
    "arch": "amd64",
    "cpuModel": "Intel(R) Xeon(R) Gold 6248",
    "physicalCores": 8,
    "logicalCores": 16,
    "memTotal": 34359738368,
    "bootTime": 1790000000000,
    "goVersion": "go1.24.0",
    "pid": 12345,
    "startTime": 1790570000000
  },
  "store": {"type": "tdengine", "ready": true, "lastError": "", "lastErrorAt": 0, "lastWriteAt": 1790578795000, "dropped": 0},
  "metrics": {
    "cpu.usage": [{"series": "", "value": 23.5}],
    "disk.used_pct": [{"series": "/", "value": 61.2}, {"series": "/data", "value": 40.8}]
  },
  "routes": [
    {"route": "/api/v1/users", "requests": 12, "qps": 0.8, "avgMs": 6.3, "p50": 5, "p95": 12, "p99": 15, "rate4xx": 0, "rate5xx": 0}
  ],
  "redis": {"addr": "127.0.0.1:6379", "up": true, "version": "7.2.4", "mode": "standalone", "role": "master", "os": "Linux", "connectedSlaves": 0, "maxmemory": 0, "maxmemoryPolicy": "noeviction", "keyspace": [{"db": "db0", "keys": 120, "expires": 30}]},
  "mysql": null,
  "postgres": null,
  "milvus": null,
  "es": null,
  "firing": 0
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| enabled | boolean | 是否启用服务器监控（`monitor.enabled`） |
| host | string | 主机名 |
| interval | integer | 采集周期（秒） |
| time | integer | 最近一次采集的毫秒时间戳，尚未采集时为 0，此时 `metrics` 为空对象 |
| info | object | 主机静态信息，启动时采集一次；`memTotal` 为字节，`bootTime`、`startTime`（服务启动时间）为毫秒时间戳 |
| store.type | string | 时序库类型：`tdengine`，或 `memory`（未配置时序库） |
| store.ready | boolean | 时序库是否已初始化可写 |
| store.lastError | string | 最近一次写入或初始化失败的原因 |
| store.lastErrorAt | integer | 最近一次失败的毫秒时间戳 |
| store.lastWriteAt | integer | 最近一次成功写入的毫秒时间戳 |
| store.dropped | integer | 累计丢弃的数据点数 |
| metrics | object | 键为指标 `key`，值为各序列最新值 `[{series, value}]`，`value` 为 `null` 表示本次未采集到；本次没有数据的指标不出现 |
| routes | object[] | 请求数最多的接口统计，最多 10 条，不含汇总项；没有请求时为 `null` |
| routes[].route | string | 路由模板，如 `/api/v1/users`（不区分 HTTP 方法）；未匹配路由记为 `_unmatched`，路由数超过 200 后的新路由记为 `_other`；WebSocket 请求不统计 |
| routes[].requests | integer | 本采集周期内的请求数 |
| routes[].qps | number | 每秒请求数 |
| routes[].avgMs、p50、p95、p99 | number | 平均、分位响应时间（毫秒） |
| routes[].rate4xx、rate5xx | number | 4xx、5xx 占比（百分比） |
| redis | object | Redis 信息（`addr`、`up`、`error`、`version`、`mode`、`role`、`os`、`connectedSlaves`、`maxmemory`、`maxmemoryPolicy`、`keyspace[]`），未接入时为 `null` |
| mysql | object | MySQL 信息（`addr`、`database`、`up`、`error`、`version`、`versionComment`、`maxConnections`、`bufferPoolSize`、`readOnly`、`characterSet`、`slowQueryLog`、`longQueryTime`），未启用或未配置 `mysql.host` 时为 `null` |
| postgres | object | PostgreSQL 信息（`addr`、`database`、`up`、`error`、`version`、`versionFull`、`maxConnections`、`sharedBuffers`、`inRecovery`、`encoding`、`logMinDuration`、`extensions`），未启用或未配置 `monitor.postgres` 时为 `null` |
| milvus | object | Milvus 信息（`addr`、`metricsAddr`、`database`、`up`、`error`、`metricsError`、`version`、`databases`、`collections[]`、`truncated`），未启用或未配置 `milvus.address` 时为 `null` |
| es | object | Elasticsearch 信息（`addr`、`up`、`error`、`statsError`、`clusterName`、`version`、`distribution`、`status`、`nodes[]`、`indices[]`、`truncated`），未启用或未配置 `monitor.elasticsearch` 时为 `null` |
| firing | integer | 正在告警的序列数 |

各组件对象中的 `error`（以及 `metricsError`、`statsError`）只在出错时出现。

### GET /api/v1/monitor/metrics

- 简介：获取监控指标清单
- 权限：登录 + API 授权

返回全部可查询、可配置告警的指标，见上文「指标清单」。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/monitor/metrics
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {"key": "cpu.usage", "name": "CPU 使用率", "group": "host", "unit": "percent"},
  {"key": "disk.used_pct", "name": "磁盘使用率", "group": "host", "unit": "percent", "seriesTag": "mount"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| key | string | 指标标识 |
| name | string | 指标名称 |
| group | string | 分组：`host`、`process`、`http`、`app`、`redis`、`mysql`、`postgres`、`milvus`、`es` |
| unit | string | 单位，见上文 |
| seriesTag | string | 有多条序列时区分用的标签，如 `mount`；单序列指标不返回该字段 |

### GET /api/v1/monitor/series

- 简介：查询监控指标趋势
- 权限：登录 + API 授权

按时间窗口聚合查询多个指标的趋势。聚合窗口按时间跨度自动选择（使每条序列约 300 个点，且不小于采集周期），起止时间对齐到窗口边界。时序库可用时查询 TDengine，不可用或未配置时改用内存中的近期数据；每个指标最多返回 64 条序列。

时间范围二选一：

- 传 `range` 快捷范围（不传 `start` 时生效），终点为当前时间；
- 传 `start`、`end` 毫秒时间戳。`end` 超过当前时间 1 分钟时截断为当前时间 + 1 分钟。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| metrics | query | string | 是 | 逗号分隔的指标 `key` | 1–30 个，须为已登记的指标 |
| range | query | string | 否 | 快捷范围，默认 `1h` | `15m`、`30m`、`1h`、`3h`、`6h`、`12h`、`24h`、`7d`、`30d` |
| start | query | integer | 否 | 起始毫秒时间戳；传入时忽略 `range` | 与 `end` 同时传入，`start` < `end` |
| end | query | integer | 否 | 结束毫秒时间戳 | 跨度 1 分钟到 31 天 |

#### 请求示例

```http
GET /api/v1/monitor/series?metrics=cpu.usage,disk.used_pct&range=1h
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "from": 1790575200000,
  "to": 1790578800000,
  "results": [
    {
      "metric": "cpu.usage",
      "step": 15,
      "source": "tdengine",
      "series": [{"name": "", "data": [[1790575200000, 21.4], [1790575215000, null]]}]
    },
    {
      "metric": "disk.used_pct",
      "step": 15,
      "source": "tdengine",
      "series": [{"name": "/", "data": [[1790575200000, 61.2]]}]
    }
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| from、to | integer | 本次查询的起止毫秒时间戳（未对齐到窗口边界） |
| results[] | object[] | 与 `metrics` 顺序一致 |
| results[].metric | string | 指标 `key` |
| results[].step | integer | 聚合窗口（秒） |
| results[].source | string | 数据来源：`tdengine` 或 `memory` |
| results[].series | object[] | 各序列，没有数据时为 `null` 或空数组 |
| results[].series[].name | string | 序列名（`seriesTag` 对应的标签值），单序列指标为空 |
| results[].series[].data | array | `[毫秒时间戳, 窗口聚合值]`，值为 `null` 表示该窗口无数据；聚合方式为平均值，部分指标（延迟、运行时长等）取最大值 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 时间范围无效 | `range` 不在可选值内且未传 `start`；或 `start`、`end` 不是整数、缺少其一、`start` ≥ `end` |
| 400 | 参数错误: 服务器监控未启用 | `monitor.enabled` 为 `false` |
| 400 | 参数错误: 指标数量需为1-30个 | `metrics` 为空或超过 30 个 |
| 400 | 参数错误: 未知指标：cpu.foo | 指标 `key` 未登记 |
| 400 | 参数错误: 时间范围需为1分钟到31天 | 跨度小于 1 分钟或大于 31 天 |
| 500 | 系统异常: 查询时序库失败：… | TDengine 查询失败，且内存缓冲未覆盖查询起点 |

### GET /api/v1/monitor/alert-rules

- 简介：查询告警规则
- 权限：登录 + API 授权

返回全部告警规则，按 ID 升序，不分页。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/monitor/alert-rules
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字段见上文「告警规则模型」：

```json
[
  {
    "id": 1,
    "name": "CPU 使用率过高",
    "metric": "cpu.usage",
    "series": "",
    "operator": ">",
    "threshold": 90,
    "forSeconds": 300,
    "severity": "critical",
    "repeatMinutes": 60,
    "receivers": "",
    "enabled": true,
    "createdAt": "2026-09-01T10:00:00+08:00",
    "updatedAt": "2026-09-01T10:00:00+08:00"
  }
]
```

### POST /api/v1/monitor/alert-rules

- 简介：新增告警规则
- 权限：仅超级管理员

`name`、`metric`、`series`、`severity` 首尾空格会被去掉。`receivers` 可用逗号、分号（含全角）或空白分隔，去重后以英文逗号拼接保存。请求体中的 `id` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 规则名称 | 1–64 个字符 |
| metric | body | string | 是 | 指标 `key` | 须为已登记的指标 |
| series | body | string | 否 | 只判断该序列，为空时每条序列分别判断 | 单序列指标不能指定；最长 128 字节 |
| operator | body | string | 是 | 比较方式 | `>`、`>=`、`<`、`<=` |
| threshold | body | number | 是 | 阈值 | 有限数值 |
| forSeconds | body | integer | 否 | 持续时长（秒），默认 0 | 0–86400 |
| severity | body | string | 是 | 告警级别 | `info`、`warning`、`critical` |
| repeatMinutes | body | integer | 否 | 重复通知间隔（分钟），0 不重复 | 0–10080 |
| receivers | body | string | 否 | 收件邮箱，为空时发给超级管理员 | 每个须为合法邮箱，最多 20 个 |
| enabled | body | boolean | 否 | 是否启用，默认 `false` | |

#### 请求示例

```http
POST /api/v1/monitor/alert-rules
Authorization: Bearer <token>
Content-Type: application/json

{"name": "根分区使用率过高", "metric": "disk.used_pct", "series": "/", "operator": ">", "threshold": 90, "forSeconds": 60, "severity": "warning", "repeatMinutes": 240, "receivers": "ops@example.com, dba@example.com", "enabled": true}
```

#### 响应

直接返回数据，为保存后的规则：

```json
{"id": 25, "name": "根分区使用率过高", "metric": "disk.used_pct", "series": "/", "operator": ">", "threshold": 90, "forSeconds": 60, "severity": "warning", "repeatMinutes": 240, "receivers": "ops@example.com,dba@example.com", "enabled": true, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 规则名称需为1-64个字符 | 名称为空或超长 |
| 400 | 参数错误: 未知指标 | `metric` 未登记 |
| 400 | 参数错误: 该指标只有一条序列，不能指定序列 | 单序列指标传了 `series` |
| 400 | 参数错误: 序列名称过长 | `series` 超过 128 字节 |
| 400 | 参数错误: 比较方式无效 | `operator` 不在可选值内 |
| 400 | 参数错误: 阈值无效 | `threshold` 非有限数值 |
| 400 | 参数错误: 持续时长需为0-86400秒 | `forSeconds` 越界 |
| 400 | 参数错误: 重复通知间隔需为0-10080分钟 | `repeatMinutes` 越界 |
| 400 | 参数错误: 告警级别无效 | `severity` 不在可选值内 |
| 400 | 参数错误: 收件邮箱格式错误：abc | 某个收件邮箱不合法 |
| 400 | 参数错误: 收件邮箱不能超过20个 | 去重后超过 20 个 |

### PUT /api/v1/monitor/alert-rules/:id

- 简介：修改告警规则
- 权限：仅超级管理员

整体覆盖规则，请求体字段与校验同 [`POST /api/v1/monitor/alert-rules`](#post-apiv1monitoralert-rules)，未传的字段按零值保存（如不传 `enabled` 即停用）。改为只看其他序列或停用后，正在告警的序列会在下次评估时静默解除，不发送恢复通知。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 告警规则ID | > 0 |
| name 等 | body | | | 同新增接口 | 同新增接口 |

#### 请求示例

```http
PUT /api/v1/monitor/alert-rules/25
Authorization: Bearer <token>
Content-Type: application/json

{"name": "根分区使用率过高", "metric": "disk.used_pct", "series": "/", "operator": ">=", "threshold": 95, "forSeconds": 120, "severity": "critical", "repeatMinutes": 60, "receivers": "", "enabled": true}
```

#### 响应

直接返回数据，为保存后的规则（结构同新增接口）。

```json
{"id": 25, "name": "根分区使用率过高", "metric": "disk.used_pct", "series": "/", "operator": ">=", "threshold": 95, "forSeconds": 120, "severity": "critical", "repeatMinutes": 60, "receivers": "", "enabled": true, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T11:00:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 告警规则ID无效 | `id` 非正整数 |
| 400 | 参数错误: 请求体格式错误 等 | 同新增接口的参数校验，先于存在性检查 |
| 404 | 记录不存在: 告警规则不存在 | ID 不存在 |

### DELETE /api/v1/monitor/alert-rules/:id

- 简介：删除告警规则
- 权限：仅超级管理员

已产生的告警事件保留；正在告警的序列会在下次评估时静默解除，不发送恢复通知。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 告警规则ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/monitor/alert-rules/25
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "删除成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 告警规则ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 告警规则不存在 | ID 不存在 |

### POST /api/v1/monitor/alert-rules/:id/test

- 简介：发送测试告警通知
- 权限：仅超级管理员

按规则的收件人同步发送一封测试邮件（规则名后缀「（测试通知）」，当前值取阈值），用于确认邮件能送达；不生成告警事件。规则未配置收件人时发给填写了有效邮箱的已启用超级管理员。规则停用时也可发送。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 告警规则ID | > 0 |

#### 请求示例

```http
POST /api/v1/monitor/alert-rules/25/test
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "测试通知已发送，请查收", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 告警规则ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 告警规则不存在 | ID 不存在 |
| 400 | 参数错误: 规则未配置收件邮箱，且超级管理员未填写邮箱 | 没有可用的收件人 |
| 400 | 参数错误: 未配置发件邮箱 | 系统配置中未设置发件邮箱 |
| 400 | 参数错误: 收件人 ops@example.com 被拒绝：… | SMTP 拒收，其余发送失败原因同样以 `参数错误: ` 前缀返回 |

### GET /api/v1/monitor/alert-events

- 简介：分页查询告警事件
- 权限：登录 + API 授权

按触发时间倒序（相同时按 ID 倒序）。已恢复且触发时间超过 90 天的事件会被自动清理。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码 | 见分页约定 |
| count | query | integer | 否 | 每页条数 | 见分页约定 |
| status | query | string | 否 | 状态，精确匹配：`firing` 告警中、`resolved` 已恢复 | |
| severity | query | string | 否 | 级别，精确匹配：`info`、`warning`、`critical` | |
| ruleId | query | integer | 否 | 告警规则ID | 须为非负整数 |

#### 请求示例

```http
GET /api/v1/monitor/alert-events?page=1&count=10&status=firing
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "id": 108,
      "ruleId": 3,
      "ruleName": "磁盘使用率过高",
      "metric": "disk.used_pct",
      "series": "/data",
      "severity": "warning",
      "operator": ">",
      "threshold": 85,
      "value": 88.6,
      "status": "firing",
      "firedAt": "2026-09-28T09:30:00+08:00",
      "resolvedAt": null,
      "notifiedAt": "2026-09-28T09:30:01+08:00",
      "notifyError": "",
      "ackBy": "",
      "ackAt": null
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| ruleId、ruleName | integer、string | 触发时的规则ID和名称（规则删除后仍保留） |
| metric、series | string | 指标和序列 |
| severity、operator、threshold | | 触发时的规则条件快照 |
| value | number | 最近一次评估时的值 |
| status | string | `firing` 或 `resolved` |
| firedAt | string | 触发时间 |
| resolvedAt | string | 恢复时间，未恢复为 `null` |
| notifiedAt | string | 最近一次通知成功的时间，未成功为 `null` |
| notifyError | string | 最近一次通知失败的原因，成功时为空 |
| ackBy | string | 确认人昵称（无昵称时为用户名） |
| ackAt | string | 确认时间，未确认为 `null` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `ruleId` 不是非负整数 |

### PUT /api/v1/monitor/alert-events/:id/ack

- 简介：确认告警事件
- 权限：登录 + API 授权

记录确认人和确认时间，不影响告警状态和后续通知。每个事件只能确认一次。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 告警事件ID | > 0 |

#### 请求示例

```http
PUT /api/v1/monitor/alert-events/108/ack
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已确认", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 告警事件ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 告警事件不存在 | ID 不存在 |
| 400 | 参数错误: 告警事件已确认 | 已被确认过 |
