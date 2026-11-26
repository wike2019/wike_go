# 操作日志

路径前缀 `/api/v1/operation-logs`，代码见 `server/controller/operationLog.go`，前端调用见 `web/src/api/operationLog.ts`，类型见 `web/src/types/operationLog.ts`。

## 记录规则

操作日志由全局中间件 `record` 写入，没有新增、删除接口：

- 只记录**已登录用户**发起的非只读请求（GET、HEAD、OPTIONS 以外）。未登录、Token 无效（401）或未通过 API 授权（403）的请求，以及 `POST /api/v1/mail/preview` 不记录。
- 处理成功、业务失败和 panic 都会记录。`status` 为业务失败时的业务错误码（如 400、404），否则为 HTTP 状态码；panic 时为抛出的状态码，未知 panic 为 500。
- 操作人（`username`、`nickname`）和 API 信息（`apiGroup`、`apiDesc`）为操作发生时的快照；`path` 为实际请求路径（如 `/api/v1/users/2/password`），不是路由模板。
- 请求体、响应体：JSON 中字段名（忽略大小写，去掉 `_`、`-`、空格后）包含 `password`、`token`、`secret`、`apikey`、`authorization`、`credential` 的值替换为 `******`；超过 16 KiB 截断并以 `...(已截断)` 结尾。以下情况不记录内容，改为固定文本：

| 情况 | 请求体 | 响应体 |
| --- | --- | --- |
| `/api/v1/settings` 下的接口 | `[系统配置，内容不记录]` | `[系统配置，内容不记录]` |
| `/api/v1/mail/` 下的接口 | `[邮件内容，不记录]` | 正常记录 |
| `multipart/*` 文件上传 | `[文件上传，内容不记录]` | 正常记录 |
| 文件下载（响应带 `Content-Disposition`） | 正常记录 | `[文件下载，内容不记录]` |
| SSE 流式响应 | 正常记录 | `[流式响应，内容不记录]` |

操作日志不受数据范围限制，被授权的账号可以看到所有用户的操作。

### GET /api/v1/operation-logs

- 简介：分页查询操作日志
- 权限：登录 + API 授权

按 `id` 倒序（最新在前）分页返回，列表不含 `request`、`response`，需要时调用 [`GET /api/v1/operation-logs/:id`](#get-apiv1operation-logsid)。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码 | 见 README「分页」 |
| count | query | integer | 否 | 每页条数 | 见 README「分页」 |
| operator | query | string | 否 | 按操作人用户名或昵称模糊搜索，首尾空格会被去掉 | |
| method | query | string | 否 | 按 HTTP 方法精确匹配，如 `POST` | 区分大小写 |
| path | query | string | 否 | 按请求路径模糊搜索，首尾空格会被去掉 | |
| status | query | integer | 否 | 按状态精确匹配，0 或省略表示不限 | 整数 |
| startTime | query | string | 否 | 操作时间下限（含），按服务器本地时区解析 | 格式 `YYYY-MM-DD HH:mm:ss` |
| endTime | query | string | 否 | 操作时间上限（含），按服务器本地时区解析 | 格式 `YYYY-MM-DD HH:mm:ss` |

#### 请求示例

```http
GET /api/v1/operation-logs?page=1&count=10&method=PUT&startTime=2026-09-01%2000:00:00&endTime=2026-09-28%2023:59:59
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "id": 128,
      "createdAt": "2026-09-28T10:00:00+08:00",
      "userId": 1,
      "username": "admin",
      "nickname": "超级管理员",
      "ip": "192.168.1.10",
      "method": "PUT",
      "path": "/api/v1/users/2/password",
      "apiGroup": "用户管理",
      "apiDesc": "重置用户密码",
      "status": 200,
      "errorMsg": "",
      "latency": 12,
      "traceId": "",
      "userAgent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/139.0.0.0"
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 日志ID |
| createdAt | string | 操作时间 |
| userId | integer | 操作人用户ID |
| username | string | 操作人用户名（快照），用户已删除时可能为空 |
| nickname | string | 操作人昵称（快照） |
| ip | string | 客户端 IP |
| method | string | HTTP 方法 |
| path | string | 实际请求路径 |
| apiGroup | string | API 分组（快照），未登记的路由为空 |
| apiDesc | string | API 简介（快照），未登记的路由为空 |
| status | integer | 业务失败时为业务错误码，否则为 HTTP 状态码 |
| errorMsg | string | 失败原因，不带「参数错误: 」等前缀；成功时为空 |
| latency | integer | 耗时（毫秒） |
| traceId | string | 追踪ID，当前为空 |
| userAgent | string | 浏览器 User-Agent |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `status` 不是整数 |
| 400 | 参数错误: 时间格式应为 2006-01-02 15:04:05 | `startTime` 或 `endTime` 格式错误（`msg` 中的时间为 Go 的格式模板，原样返回） |

### GET /api/v1/operation-logs/:id

- 简介：获取操作日志详情
- 权限：登录 + API 授权

在列表字段基础上返回 `request`、`response`。返回前按当前的脱敏规则重新处理（系统配置接口的日志固定为 `[系统配置，内容不记录]`，其他 JSON 内容再次遮盖敏感字段），防止升级前保存的凭据通过详情接口泄露。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 操作日志ID | > 0 |

#### 请求示例

```http
GET /api/v1/operation-logs/128
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "id": 128,
  "createdAt": "2026-09-28T10:00:00+08:00",
  "userId": 1,
  "username": "admin",
  "nickname": "超级管理员",
  "ip": "192.168.1.10",
  "method": "PUT",
  "path": "/api/v1/users/2/password",
  "apiGroup": "用户管理",
  "apiDesc": "重置用户密码",
  "status": 200,
  "errorMsg": "",
  "latency": 12,
  "traceId": "",
  "userAgent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/139.0.0.0",
  "request": "{\"password\":\"******\"}",
  "response": "{\"code\":200,\"msg\":\"密码已重置\",\"traceId\":\"\"}"
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| request | string | 请求体（已脱敏、可能截断），为空时不返回该字段 |
| response | string | 响应体（已脱敏、可能截断），为空时不返回该字段 |

其余字段同列表。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 操作日志ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 操作日志不存在 | 日志不存在 |
