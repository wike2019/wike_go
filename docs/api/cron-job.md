# 定时任务

路径前缀 `/api/v1/cron-jobs`，代码见 `server/controller/cronJob.go`，调度和执行见 `core/kernel/cronJob.go`、`core/kernel/cronScript.go`、`core/kernel/cronWebhook.go`，模型见 `core/model/job.go`，前端调用见 `web/src/api/cronJob.ts`。

任务分三类，任务名在各类之间唯一：

- `func`：代码中通过 `GCore.Cron` 注册的函数任务。首次启动时按注册值入库，之后表达式、说明和启用状态以数据库为准；只能修改表达式、说明、启用状态和手动触发，不能编辑执行内容或删除。代码中不再注册的函数任务在启动时连同执行日志一起删除。
- `script`：页面上创建的脚本任务。脚本写入临时文件后以「解释器 文件路径」在服务工作目录下执行，合并标准输出和标准错误；超时或退出码非 0 视为失败，类 Unix 系统上超时会结束整个进程组。
- `webhook`：页面上创建的 Webhook 任务。按配置发送 HTTP 请求（跟随重定向），有请求体且未指定 `Content-Type` 时按 `application/json` 发送；超时或状态码非 2xx 视为失败。

新增、编辑脚本或 Webhook 任务和删除任务（`POST /api/v1/cron-jobs`、`PUT /api/v1/cron-jobs/:id/script`、`DELETE /api/v1/cron-jobs/:id`）仅超级管理员可用，普通账号即使被授权也返回 HTTP 403「脚本和Webhook任务可在服务器上执行任意命令或请求内网地址，仅超级管理员可维护」。

**cron 表达式**：6 段「秒 分 时 日 月 周」，周可省略（即 5 段时为「秒 分 时 日 月」，与 Unix crontab 的 5 段含义不同）；也支持 `@daily`、`@hourly`、`@every 1h30m` 等描述符。多余空白会被压缩为一个空格。同一任务上一次执行尚未结束时，本次调度被跳过。修改任务后立即重建调度，正在执行的任务不受影响。

执行日志保留 `log_retention_days`（默认 90）天，由内置函数任务 `CleanExpiredLogs` 每天 3 点清理。

## 任务对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 任务ID |
| name | string | 任务名 |
| type | string | `func`、`script`、`webhook` |
| remark | string | 说明 |
| func | string | 函数任务注册的执行函数全名，其他类型为空 |
| interpreter | string | 脚本解释器：`bash`、`sh`、`python3`、`node`，仅 `script` |
| script | string | 脚本内容，仅 `script` |
| method | string | 请求方法：`GET`、`POST`、`PUT`、`PATCH`、`DELETE`，仅 `webhook` |
| url | string | 请求地址，仅 `webhook` |
| headers | string | 请求头，每行一个 `Name: Value`，仅 `webhook` |
| body | string | 请求体，仅 `webhook` |
| timeout | integer | 超时时间（秒），`func` 为 0 |
| cron | string | cron 表达式 |
| enabled | boolean | 是否启用 |

## 执行日志对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 日志ID |
| createdAt | string | 开始执行时间 |
| jobId | integer | 任务ID |
| jobName | string | 执行时的任务名 |
| manual | boolean | 是否为手动触发 |
| success | boolean | 是否成功 |
| error | string | 失败原因：函数任务的 panic 信息、「执行超时（超过 30s）」、「exit status 1」、「请求超时（超过 30s）」、「响应状态码 500」等 |
| output | string | 脚本的标准输出和标准错误，或 Webhook 的响应状态行和响应体（如 `HTTP/1.1 200 OK\n\n{...}`），超过 64KB 截断并追加「...（输出超过 64KB，已截断）」；函数任务为空 |
| duration | integer | 执行耗时（毫秒） |

### GET /api/v1/cron-jobs

- 简介：分页查询定时任务
- 权限：登录 + API 授权

按 ID 升序。每项在任务对象的基础上附带下次执行时间和最近一次执行记录。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码 | 见分页约定 |
| count | query | integer | 否 | 每页条数 | 见分页约定 |
| name | query | string | 否 | 按任务名或说明模糊搜索，首尾空格会被去掉 | |
| type | query | string | 否 | 任务类型，精确匹配：`func`、`script`、`webhook` | |
| enabled | query | boolean | 否 | 是否启用 | `true`/`false`（或 `1`/`0`） |

#### 请求示例

```http
GET /api/v1/cron-jobs?page=1&count=10&type=webhook
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "id": 3,
      "name": "同步报表",
      "type": "webhook",
      "remark": "每天 8 点通知报表服务",
      "func": "",
      "interpreter": "",
      "script": "",
      "method": "POST",
      "url": "https://report.example.com/api/sync",
      "headers": "Authorization: Bearer <token>",
      "body": "{\"date\":\"today\"}",
      "timeout": 30,
      "cron": "0 0 8 * * *",
      "enabled": true,
      "nextRunAt": "2026-09-29T08:00:00+08:00",
      "lastRun": {
        "id": 120,
        "createdAt": "2026-09-28T08:00:00+08:00",
        "jobId": 3,
        "jobName": "同步报表",
        "manual": false,
        "success": true,
        "error": "",
        "output": "HTTP/1.1 200 OK\n\n{\"ok\":true}",
        "duration": 182
      }
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| 任务对象字段 | | 见上文「任务对象」 |
| nextRunAt | string | 下次执行时间；任务停用或表达式永不触发时为 `null` |
| lastRun | object | 最近一次执行记录，见上文「执行日志对象」；从未执行时为 `null` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `enabled` 不是布尔值 |

### POST /api/v1/cron-jobs

- 简介：新增脚本或Webhook任务
- 权限：仅超级管理员

只校验和保存与 `type` 对应的字段，另一类型的字段不会保存。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| type | body | string | 否 | 任务类型，默认 `script` | `script`、`webhook` |
| name | body | string | 是 | 任务名，首尾空格会被去掉 | 1–50 个字符，不能与任何任务重名 |
| remark | body | string | 否 | 说明，首尾空格会被去掉 | 最多 200 个字符 |
| cron | body | string | 是 | cron 表达式 | 见上文 |
| enabled | body | boolean | 否 | 是否启用，默认 `false` | |
| timeout | body | integer | 是 | 超时时间（秒） | 1–86400 |
| interpreter | body | string | `script` 必填 | 解释器 | `bash`、`sh`、`python3`、`node` |
| script | body | string | `script` 必填 | 脚本内容 | 不能为空白，最大 64KB |
| method | body | string | `webhook` 必填 | 请求方法，首尾空格去掉并转为大写 | `GET`、`POST`、`PUT`、`PATCH`、`DELETE` |
| url | body | string | `webhook` 必填 | 请求地址，首尾空格会被去掉 | 带主机名的 `http://` 或 `https://` 地址，最长 2048 字节 |
| headers | body | string | 否 | 请求头，每行一个 `Name: Value`，空行忽略；首尾空白会被去掉 | 最大 8KB；名称不能为空或含空白 |
| body | body | string | 否 | 请求体 | 最大 64KB |

#### 请求示例

```http
POST /api/v1/cron-jobs
Authorization: Bearer <token>
Content-Type: application/json

{"type": "script", "name": "清理临时文件", "remark": "每天凌晨清理", "cron": "0 30 2 * * *", "enabled": true, "timeout": 300, "interpreter": "bash", "script": "find /tmp/app -mtime +7 -delete\necho done"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "新增成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 请输入任务名 | `name` 为空 |
| 400 | 参数错误: 任务名不能超过50个字符 | `name` 超长 |
| 400 | 参数错误: 请输入cron表达式 | `cron` 为空 |
| 400 | 参数错误: cron表达式格式错误：… | 表达式无法解析，后接解析错误 |
| 400 | 参数错误: 说明不能超过200个字符 | `remark` 超长 |
| 400 | 参数错误: 超时时间需在1到86400秒之间 | `timeout` 越界或未传 |
| 400 | 参数错误: 任务类型只能是脚本或Webhook | `type` 不是 `script`、`webhook` |
| 400 | 参数错误: 请选择支持的解释器：bash、sh、python3、node | `interpreter` 不在可选值内 |
| 400 | 参数错误: 请输入脚本内容 | `script` 为空白 |
| 400 | 参数错误: 脚本不能超过64KB | `script` 超过 65536 字节 |
| 400 | 参数错误: 请选择支持的请求方法：GET、POST、PUT、PATCH、DELETE | `method` 不在可选值内 |
| 400 | 参数错误: 请输入请求地址 | `url` 为空 |
| 400 | 参数错误: 请求地址不能超过2048个字符 | `url` 超过 2048 字节 |
| 400 | 参数错误: 请求地址需为以 http:// 或 https:// 开头的完整地址 | `url` 协议不对或没有主机名 |
| 400 | 参数错误: 请求头不能超过8KB | `headers` 超过 8192 字节 |
| 400 | 参数错误: 请求体不能超过64KB | `body` 超过 65536 字节 |
| 400 | 参数错误: 第 2 行请求头格式应为 Name: Value | 某行没有冒号，或名称为空、含空白 |
| 400 | 参数错误: 任务名已存在 | 与已有任务重名 |

### PUT /api/v1/cron-jobs/:id

- 简介：编辑定时任务
- 权限：登录 + API 授权

修改任意类型任务的表达式和说明，其他字段不变。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0 |
| cron | body | string | 是 | cron 表达式 | 见上文 |
| remark | body | string | 否 | 说明，首尾空格会被去掉；不传即清空 | 最多 200 个字符 |

#### 请求示例

```http
PUT /api/v1/cron-jobs/1
Authorization: Bearer <token>
Content-Type: application/json

{"cron": "0 0 4 * * *", "remark": "每天 4 点清理过期日志"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON |
| 400 | 参数错误: 请输入cron表达式 | `cron` 为空 |
| 400 | 参数错误: cron表达式格式错误：… | 表达式无法解析 |
| 400 | 参数错误: 说明不能超过200个字符 | `remark` 超长 |

### PUT /api/v1/cron-jobs/:id/script

- 简介：编辑脚本或Webhook任务
- 权限：仅超级管理员

整体修改脚本或 Webhook 任务的任务名、说明、表达式、超时时间和执行内容。类型不可修改（请求体中的 `type` 被忽略，按任务原类型校验）；启用状态不在这里修改（`enabled` 被忽略），见 [`PUT /api/v1/cron-jobs/:id/enabled`](#put-apiv1cron-jobsidenabled)。另一类型的字段会被清空。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0，须为 `script` 或 `webhook` 任务 |
| name 等 | body | | | 同 [`POST /api/v1/cron-jobs`](#post-apiv1cron-jobs)，`type`、`enabled` 除外 | 同新增接口；重名检查排除自身 |

#### 请求示例

```http
PUT /api/v1/cron-jobs/3/script
Authorization: Bearer <token>
Content-Type: application/json

{"name": "同步报表", "remark": "每天 8 点通知报表服务", "cron": "0 0 8 * * *", "timeout": 30, "method": "POST", "url": "https://report.example.com/api/sync", "headers": "Authorization: Bearer <token>\nX-Source: wike", "body": "{\"date\":\"today\"}"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 代码中注册的任务不能编辑执行内容或删除 | 任务类型为 `func` |
| 400 | 参数错误: 请求体格式错误 等 | 同新增接口的校验 |

### DELETE /api/v1/cron-jobs/:id

- 简介：删除脚本或Webhook任务
- 权限：仅超级管理员

同时删除该任务的全部执行日志。正在执行的任务不会被中断。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0，须为 `script` 或 `webhook` 任务 |

#### 请求示例

```http
DELETE /api/v1/cron-jobs/3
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
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 代码中注册的任务不能编辑执行内容或删除 | 任务类型为 `func` |

### PUT /api/v1/cron-jobs/:id/enabled

- 简介：启用或停用定时任务
- 权限：登录 + API 授权

适用于全部类型的任务，修改后立即重建调度。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0 |
| enabled | body | boolean | 是 | 是否启用 | 必须传布尔值 |

#### 请求示例

```http
PUT /api/v1/cron-jobs/3/enabled
Authorization: Bearer <token>
Content-Type: application/json

{"enabled": false}
```

#### 响应

操作提示，启用时 `msg` 为「已启用」，停用时为「已停用」：

```json
{"code": 200, "msg": "已停用", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或缺少 `enabled` |

### POST /api/v1/cron-jobs/:id/trigger

- 简介：手动触发定时任务
- 权限：登录 + API 授权

在后台立即执行一次任务，不影响原有调度；停用的任务也可以触发。脚本和 Webhook 任务按数据库中当前的配置执行。接口立即返回，执行结果写入执行日志（`manual` 为 `true`）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0 |

#### 请求示例

```http
POST /api/v1/cron-jobs/3/trigger
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已触发，执行结果请查看日志", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 任务正在执行中，请稍后再试 | 该任务上一次执行（定时或手动）尚未结束 |
| 404 | 记录不存在: 任务不存在或未在代码中注册 | 函数任务在当前进程中没有注册 |

### GET /api/v1/cron-jobs/:id/logs

- 简介：分页查询定时任务执行日志
- 权限：登录 + API 授权

按 ID 倒序（最新的在前）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 定时任务ID | > 0 |
| page | query | integer | 否 | 页码 | 见分页约定 |
| count | query | integer | 否 | 每页条数 | 见分页约定 |
| success | query | boolean | 否 | 是否成功 | `true`/`false`（或 `1`/`0`） |
| startTime | query | string | 否 | 开始时间下限（含），服务器本地时区 | 格式 `YYYY-MM-DD HH:mm:ss` |
| endTime | query | string | 否 | 开始时间上限（含），服务器本地时区 | 格式 `YYYY-MM-DD HH:mm:ss` |

#### 请求示例

```http
GET /api/v1/cron-jobs/3/logs?page=1&count=10&success=false&startTime=2026-09-01%2000:00:00&endTime=2026-09-28%2023:59:59
Authorization: Bearer <token>
```

#### 响应

分页列表，字段见上文「执行日志对象」：

```json
{
  "code": 200,
  "data": [
    {
      "id": 118,
      "createdAt": "2026-09-26T08:00:00+08:00",
      "jobId": 3,
      "jobName": "同步报表",
      "manual": false,
      "success": false,
      "error": "响应状态码 502",
      "output": "HTTP/1.1 502 Bad Gateway\n\nbad gateway",
      "duration": 95
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 定时任务ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 定时任务不存在 | ID 不存在 |
| 400 | 参数错误: 查询参数格式错误 | `success` 不是布尔值 |
| 400 | 参数错误: 时间格式应为 2006-01-02 15:04:05 | `startTime` 或 `endTime` 格式错误 |
