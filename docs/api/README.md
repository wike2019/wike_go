# 接口文档

本目录记录后端 `server` 通过 `kernel.Router` 注册的全部 HTTP 接口，按 API 分组（控制器的 `GroupName()`）每组一个文件。接口的分组和简介与「API管理」页面、`sys_apis` 表中的记录一致。

新增、修改或删除接口时必须在同一次改动中更新对应文档，并运行校验测试（见文末「文档规范」）。

## 分组索引

| 分组 | 文档 | 路径前缀 | 接口数 |
| --- | --- | --- | --- |
| 登录认证 | [auth.md](./auth.md) | `/api/v1/auth` | 4 |
| 菜单管理 | [menu.md](./menu.md) | `/api/v1/menus` | 6 |
| 角色管理 | [role.md](./role.md) | `/api/v1/roles` | 10 |
| API管理 | [api.md](./api.md) | `/api/v1/apis` | 5 |
| 部门管理 | [dept.md](./dept.md) | `/api/v1/depts` | 6 |
| 用户管理 | [user.md](./user.md) | `/api/v1/users` | 8 |
| 字典管理 | [dictionary.md](./dictionary.md) | `/api/v1/dictionaries` | 8 |
| 字典项管理 | [dictionary-detail.md](./dictionary-detail.md) | `/api/v1/dictionary-details` | 3 |
| 系统配置 | [setting.md](./setting.md) | `/api/v1/settings` | 8 |
| 操作日志 | [operation-log.md](./operation-log.md) | `/api/v1/operation-logs` | 2 |
| 登录日志 | [login-log.md](./login-log.md) | `/api/v1/login-logs` | 1 |
| 在线用户 | [online.md](./online.md) | `/api/v1/online-users` | 2 |
| 服务器状态 | [server.md](./server.md) | `/api/v1/server` | 1 |
| 服务器监控 | [monitor.md](./monitor.md) | `/api/v1/monitor` | 10 |
| 文件日志 | [file-log.md](./file-log.md) | `/api/v1/file-logs` | 3 |
| 视频会议 | [meeting.md](./meeting.md) | `/api/v1/meeting` | 6 |
| SQL导出 | [sql-template.md](./sql-template.md) | `/api/v1/sql-templates` | 7 |
| 大模型聊天 | [ai-chat.md](./ai-chat.md) | `/api/v1/ai-chats` | 9 |
| 知识库 | [knowledge.md](./knowledge.md) | `/api/v1/kb` | 27 |
| 定时任务 | [cron-job.md](./cron-job.md) | `/api/v1/cron-jobs` | 8 |
| 邮件发送 | [mail.md](./mail.md) | `/api/v1/mail` | 15 |
| 流程设计 | [workflow-design.md](./workflow-design.md) | `/api/v1/workflow/definitions` | 13 |
| 工作流 | [workflow.md](./workflow.md) | `/api/v1/workflow` | 14 |
| 流程监控 | [workflow-monitor.md](./workflow-monitor.md) | `/api/v1/workflow/monitor` | 4 |

## 基础约定

- **基址**：服务监听 `server/config.yaml` 的 `port`（默认 `8888`），全部接口位于 `/api/v1` 下，如 `http://127.0.0.1:8888/api/v1/auth/login`。前端通过 `VITE_API_BASE=/api/v1` 访问，开发时由 Vite 代理到后端。
- **编码**：请求体和响应体均为 UTF-8 的 JSON（`Content-Type: application/json`），文件上传、文件下载和流式接口除外，见下文。
- **路径参数**：文档中的 `:id` 等为路由模板，调用时替换为实际值。ID 均为正整数，非法或为 0 时返回 `参数错误: xxID无效`。
- **时间**：JSON 中的时间字段为 RFC 3339 格式并带时区，如 `2026-09-28T10:00:00+08:00`；查询参数中的时间范围（`startTime`、`endTime` 等）以接口文档为准。
- **非 `/api` 路由**：服务同时托管前端单页应用（`kernel.SPAHandler`），`/api` 之外的 GET、HEAD 请求返回静态文件或 `index.html`。这些不是接口，不在本文档和校验范围内。

## 认证

除下列公开接口外，所有接口都需要在请求头携带登录返回的 Token：

```http
Authorization: Bearer <token>
```

- Token 由 [`POST /api/v1/auth/login`](./auth.md) 或 [`POST /api/v1/auth/login/verify`](./auth.md) 签发，有效期由 `token_expire_hours` 配置，默认 24 小时。
- 每个账号同一时间只有一个有效会话：再次登录后旧 Token 失效，返回 401「账号已在其他地方登录，请重新登录」。被强制下线、重置密码、禁用账号后旧 Token 也会失效。
- 缺少或无效的 Token 返回 **HTTP 401**：`{"code": 401, "msg": "登录已失效，请重新登录", "trace_id": ""}`。前端收到 401 后跳转登录页。

**公开接口**（无需 Token）：

| 接口 | 说明 |
| --- | --- |
| `POST /api/v1/auth/login` | 账号密码登录 |
| `POST /api/v1/auth/login/verify` | 新登录地点邮箱验证码确认 |
| `GET /api/v1/health` | 健康检查（内置接口，见下文） |
| `GET /api/v1/meeting/ws` | 会议信令 WebSocket，凭入会凭证 `ticket` 鉴权 |
| `GET /api/v1/kb/images/:id` | 知识库图片，凭签名链接访问 |

## 授权

- **超级管理员**（`isAdmin: true`）不受 API 授权和数据范围限制。
- **登录后的基础接口**：`GET /api/v1/auth/profile`、`POST /api/v1/auth/logout`、`GET /api/v1/menus/tree` 对所有登录用户开放，无需授权。
- **普通账号**访问其他接口时，必须有角色被授予该接口的 **HTTP 方法 + 路由模板**（如 `PUT /api/v1/users/:id/password`），否则返回 **HTTP 403**：`{"code": 403, "msg": "无权访问该接口", "trace_id": ""}`。授权变更立即生效。
- **仅超级管理员**：以下写接口（非 GET）即使已授权，普通账号也返回 HTTP 403，`msg` 说明原因：
  - `/api/v1/roles`、`/api/v1/menus`、`/api/v1/apis`、`/api/v1/settings`、`/api/v1/depts` 下的全部写接口：「仅超级管理员可维护授权、组织和系统配置」；
  - `PUT /api/v1/users/:id/roles`、`PUT /api/v1/users/:id/depts`：「仅超级管理员可分配角色和部门」；
  - `POST /api/v1/cron-jobs`、`PUT /api/v1/cron-jobs/:id/script`、`DELETE /api/v1/cron-jobs/:id`：「脚本和Webhook任务可在服务器上执行任意命令或请求内网地址，仅超级管理员可维护」；
  - `/api/v1/monitor/alert-rules` 下的全部写接口：「告警规则决定通知的收件人，仅超级管理员可维护」。
- **数据范围**：用户、字典等列表还会按角色的数据权限过滤（全部、本部门、本部门及下级、自定义部门、仅本人），详见各接口说明。

各接口的「权限」一项使用以下固定说法：

| 说法 | 含义 |
| --- | --- |
| 公开 | 无需 Token |
| 登录 | 需要 Token，无需 API 授权 |
| 登录 + API 授权 | 需要 Token；普通账号需被授予该接口 |
| 仅超级管理员 | 需要 Token；普通账号即使被授予该接口也返回 403 |

接口内部另有的限制（如「仅对话创建人」「仅知识库创建人或超级管理员」）在「权限」后补充说明。

## 响应格式

成功时 HTTP 状态为 200，响应体有三种形式：

1. **直接返回数据**：响应体就是数据本身（对象、数组、字符串等），没有 `code` 字段。

   ```json
   {"id": 1, "username": "admin", "nickname": "超级管理员"}
   ```

2. **操作提示**：新增、编辑、删除等写操作通常返回

   ```json
   {"code": 200, "msg": "保存成功", "traceId": ""}
   ```

3. **分页列表**：

   ```json
   {
     "code": 200,
     "data": [{"id": 1}],
     "page": {"sumPage": 3, "sumCount": 23, "page": 1, "count": 10},
     "traceId": ""
   }
   ```

   `page.sumPage` 总页数、`page.sumCount` 总条数、`page.page` 当前页、`page.count` 每页条数。

业务失败时 **HTTP 状态仍为 200**，通过 `code` 区分：

```json
{"code": 400, "msg": "参数错误: 用户名已存在", "data": null, "trace_id": ""}
```

`msg` 由错误类别前缀和具体原因组成。部分错误由中间件或异常恢复直接返回，HTTP 状态与 `code` 相同，响应体没有前缀，如 `{"code": 413, "msg": "请求体内容太长"}`。

客户端判断规则（与 `web/src/utils/request.ts` 一致）：HTTP 状态非 2xx，或响应体含 `code` 且不等于 200，即为失败，展示 `msg`（没有时取 `message`）。

> 成功提示和列表中的字段名为 `traceId`，失败响应中为 `trace_id`。当前服务未启用请求追踪中间件，二者均为空字符串。

## 错误码

| code | HTTP 状态 | `msg` 前缀 | 场景 |
| --- | --- | --- | --- |
| 400 | 200 | `参数错误: ` | 参数缺失、格式错误、业务校验不通过 |
| 400 | 400 | 无 | 分页参数非法等由 `ctl.Error` 抛出的参数错误，`msg` 为具体原因 |
| 401 | 401 | 无 | 未登录、Token 失效或被挤下线、账号被禁用 |
| 403 | 403 | 无 | 未授予 API 权限，或普通账号访问仅超级管理员的接口 |
| 404 | 200 | `记录不存在: ` | 按 ID 操作的记录不存在 |
| 413 | 413 | 无 | 请求体超过上限 |
| 429 | 429 | 无 | 登录失败次数过多，响应头 `Retry-After` 为剩余秒数 |
| 500 | 200 | `系统异常: ` | 接口主动返回的服务端错误 |
| 500 | 500 | 无 | 数据库等内部错误，`msg` 为具体错误或 `Internal Server Error` |

各接口文档只列出该接口特有的错误，401、403、413 和 500 不再重复。

## 分页

分页接口使用查询参数 `page`、`count`：

| 参数 | 类型 | 默认值 | 约束 |
| --- | --- | --- | --- |
| `page` | integer | 1 | ≥ 1；传 0 视为默认值 |
| `count` | integer | 10 | 1–100；传 0 视为默认值 |

非整数、负数、`count` 超过 100 或偏移溢出时返回 **HTTP 400**：`{"code": 400, "msg": "分页参数无效：page 必须大于0，count 必须为1-100"}`（非整数时 `msg` 为解析错误）。

## 请求体大小

- 默认上限 1 MiB，可通过配置 `max_body_bytes` 调整；超过时返回 HTTP 413「请求体内容太长」。未提供 `Content-Length` 的流式请求在读取时同样受限。
- 知识库上传接口（`POST /api/v1/kb/bases/:id/documents/preview`、`POST /api/v1/kb/documents/:id/versions`）单独放宽为 `knowledge.max_zip_bytes` + 1 MiB，反向代理的 `client_max_body_size` 需同步调大。

## 文件上传

文件上传使用 `multipart/form-data`，文件字段和其他表单字段在对应接口中列出，「位置」一列写作 `form`。

## 文件下载

导出类接口成功时直接返回文件：

- `Content-Type` 为文件类型，如 xlsx 为 `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`；
- `Content-Disposition: attachment; filename*=UTF-8''<URL 编码的文件名>`；
- 失败时仍返回上文的 JSON 错误（HTTP 200），客户端需按 `Content-Type` 是否为 JSON 区分，参见 `web/src/utils/request.ts` 的 `download`。

## 流式响应（SSE）

大模型聊天的 `POST /api/v1/ai-chats/completions` 与 `POST /api/v1/ai-chats/:id/regenerate` 以 Server-Sent Events 返回：`Content-Type: text/event-stream`，并带 `X-Accel-Buffering: no`。参数校验失败等在开始推流之前发生的错误仍返回普通 JSON。事件类型和数据格式见 [ai-chat.md](./ai-chat.md)。反向代理需关闭响应缓冲并放宽读超时。

## 内置接口

以下接口由内核（`core/kernel/http.go`）直接注册，不经过 `kernel.Router`，不在 API 表中，也不在校验范围内：

| 接口 | 权限 | 响应 |
| --- | --- | --- |
| `GET /api/v1/health` | 公开 | 纯文本 `ok` |
| `GET /api/v1/token` | 登录 | 纯文本，一个新的 UUID。因不在 API 表中无法授权，普通账号访问返回 403，实际只有超级管理员可用 |

## 文档规范

每个分组一个文件，文件名使用 ASCII（如 `knowledge.md`），**一级标题必须与分组名完全一致**（如 `# 知识库`），并在上方「分组索引」中登记。文件内 `##` 可用于分节，`###` 只用于接口标题，接口内的小节使用 `####`。

每个接口按以下模板编写：

````markdown
### GET /api/v1/kb/bases/:id/documents

- 简介：获取文档列表
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

补充说明（可选）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |
| keyword | query | string | 否 | 按文件名模糊搜索 | |

没有参数时写「无」。位置取 `path`、`query`、`body`、`form`、`header`；嵌套字段写作 `meta.title`、`buttons[].name`。

#### 请求示例

```http
GET /api/v1/kb/bases/1/documents?page=1&count=10
Authorization: Bearer <token>
```

#### 响应

说明响应形式（直接返回数据 / 操作提示 / 分页列表 / 文件 / SSE）和字段含义。

```json
{"code": 200, "data": [], "page": {"sumPage": 0, "sumCount": 0, "page": 1, "count": 10}, "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 知识库不存在 | ID 不存在 |
````

要求：

- 接口标题为 `### 方法 完整路径`，方法和路径与注册时完全一致（包括 `:id` 等参数名）。
- `- 简介：` 与 `r.GET(path, "简介", ...)` 中的简介完全一致。
- 内容以代码为准；示例使用虚构数据，不得出现真实密码、Token、API Key 等凭据。

### 校验测试

`server/controller/apidoc_test.go` 会构建 `main.go` 挂载的全部控制器，比对注册的路由与本目录的文档：

```sh
cd server
go test ./controller -run TestApiDoc
```

测试失败时会列出：未写文档的路由（及应写入的文件）、路由已不存在的文档、分组或简介不一致的文档，以及格式错误。新增控制器时需在 `apiDocControllers` 中登记其构造函数，否则 `TestApiDocCoversMountedControllers` 会提示。
