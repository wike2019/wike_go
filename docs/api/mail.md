# 邮件发送

路径前缀 `/api/v1/mail`，代码见 `server/controller/mail.go`、`server/mailer`，前端调用见 `web/src/api/mail.ts`。

- 发件账号固定为「系统配置 → 发件邮箱」中保存的账号，接口不接受其他发件账号，也不返回 SMTP 服务器、登录账号和密码。
- 发送在后台进行：`POST /api/v1/mail/send` 写入发送记录后立即返回 `id`，状态为 `sending`，客户端轮询 [`GET /api/v1/mail/messages/:id`](#get-apiv1mailmessagesid) 查看结果。服务重启时仍在发送的记录会被标记为失败。
- 每封邮件同时带纯文本和 HTML 两部分（`multipart/alternative`），有附件时外层为 `multipart/mixed`。密送地址只用于 SMTP 投递，不写入邮件头。
- Markdown 正文在服务端渲染为带行内样式的 HTML（不支持原始 HTML）；HTML 正文会去掉脚本、事件属性、`javascript:` 链接、`<style>` 和不在白名单内的样式。预览接口返回的就是实际发送的内容。
- 收件人、抄送、密送中同一地址（不区分大小写）只保留一次，优先级为收件人 > 抄送 > 密送。
- 系统用户的可选范围受当前用户角色的数据范围约束（与用户列表一致），手动输入的地址不受限制。
- 操作日志不记录本分组接口的请求体（显示为「[邮件内容，不记录]」），预览接口不写操作日志。

限制（可在 `server/config.yaml` 的 `mail_send` 下调整，均需为正数）：

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `max_recipients` | 100 | 收件人、抄送、密送合计上限 |
| `max_subject_runes` | 200 | 主题最大字符数 |
| `max_content_bytes` | 524288 | 正文源码最大字节数（512KB） |
| `max_attachments` | 10 | 附件个数上限 |
| `max_attachment_bytes` | 10485760 | 附件总大小上限（10MB） |
| `sends_per_minute` | 5 | 每个用户每分钟最多发送的封数（含测试邮件和重发） |
| `recipients_per_hour` | 500 | 每个用户每小时最多发送的收件人总数 |

邮件地址对象 `MailAddress`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| email | string | 邮箱地址，不接受带名称的形式 |
| name | string | 显示名称，最多 64 个字符，仅用于记录展示 |
| userId | integer | 选自系统用户时为用户ID；与该用户的邮箱不一致时会被清为 0 |

### GET /api/v1/mail/meta

- 简介：获取发件邮箱和发送限制
- 权限：登录 + API 授权

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/mail/meta
Authorization: Bearer <token>
```

#### 响应

直接返回数据。未配置发件邮箱时 `configured` 为 `false`，`from`、`fromName` 为空。`selfEmail` 为当前用户的有效邮箱，没有时为空（此时不能发送测试邮件）。

```json
{
  "configured": true,
  "from": "noreply@example.com",
  "fromName": "系统通知",
  "selfEmail": "alice@example.com",
  "limits": {
    "maxRecipients": 100, "maxSubjectRunes": 200, "maxContentBytes": 524288, "maxAttachments": 10,
    "maxAttachmentBytes": 10485760, "sendsPerMinute": 5, "recipientsPerHour": 500
  }
}
```

### GET /api/v1/mail/recipients/users

- 简介：搜索可选收件用户
- 权限：登录 + API 授权；按数据范围过滤

只返回启用的用户，有邮箱的排在前面。没有有效邮箱的用户 `hasEmail` 为 `false`，页面置灰。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按用户名、昵称、邮箱模糊搜索 | |
| page | query | integer | 否 | 页码 | 见分页 |
| count | query | integer | 否 | 每页条数 | 见分页 |

#### 请求示例

```http
GET /api/v1/mail/recipients/users?keyword=ali&page=1&count=20
Authorization: Bearer <token>
```

#### 响应

分页列表。

```json
{
  "code": 200,
  "data": [{"id": 2, "username": "alice", "nickname": "爱丽丝", "email": "alice@example.com", "hasEmail": true}],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 20},
  "traceId": ""
}
```

### GET /api/v1/mail/recipients/groups

- 简介：获取可选收件部门和角色
- 权限：登录 + API 授权；成员数按数据范围统计

返回全部部门（树形）和角色的名称，`count` 为其中数据范围内有邮箱的启用成员数；部门的 `count` 不含子部门。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/mail/recipients/groups
Authorization: Bearer <token>
```

#### 响应

直接返回数据。

```json
{
  "depts": [{"id": 1, "name": "研发部", "count": 5, "children": [{"id": 2, "name": "前端组", "count": 2}]}],
  "roles": [{"id": 1, "name": "运营", "count": 3}]
}
```

### GET /api/v1/mail/recipients/expand

- 简介：按部门或角色展开收件人
- 权限：登录 + API 授权；按数据范围过滤

返回属于任一所选部门或角色、有邮箱的启用用户，按用户ID排序，最多返回 `max_recipients` 的 5 倍。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| deptIds | query | string | 否 | 部门ID，逗号分隔 | 最多 200 个 |
| roleIds | query | string | 否 | 角色ID，逗号分隔 | 最多 200 个 |
| children | query | string | 否 | 为 `1` 时包含所选部门的下级部门 | |

#### 请求示例

```http
GET /api/v1/mail/recipients/expand?deptIds=1,3&children=1&roleIds=2
Authorization: Bearer <token>
```

#### 响应

直接返回数组，字段同 [`GET /api/v1/mail/recipients/users`](#get-apiv1mailrecipientsusers)。

```json
[{"id": 2, "username": "alice", "nickname": "爱丽丝", "email": "alice@example.com", "hasEmail": true}]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 部门ID无效 | `deptIds` 含非正整数 |
| 400 | 参数错误: 角色一次最多选择200个 | ID 超过 200 个 |

### POST /api/v1/mail/preview

- 简介：预览邮件正文
- 权限：登录 + API 授权

按发送时相同的规则渲染和清理正文。编辑时会频繁调用，不写操作日志。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| format | body | string | 是 | `markdown` 或 `html` | |
| content | body | string | 否 | 正文源码 | 不超过 `max_content_bytes` |

#### 请求示例

```http
POST /api/v1/mail/preview
Authorization: Bearer <token>
Content-Type: application/json

{"format": "markdown", "content": "# 周报\n\n本周完成 **邮件发送**"}
```

#### 响应

直接返回数据。`html` 为完整的 HTML 文档，前端应放入带 `sandbox` 的 iframe 展示；`text` 为纯文本备选内容。

```json
{"html": "<!DOCTYPE html><html>…</html>", "text": "周报\n\n本周完成 邮件发送"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 正文格式无效 | `format` 不是 `markdown` 或 `html` |
| 400 | 参数错误: 正文不能超过512KB | 正文过长 |

### POST /api/v1/mail/send

- 简介：发送邮件
- 权限：登录 + API 授权

不带附件时可直接提交 JSON；带附件时使用 `multipart/form-data`，`payload` 字段为下表 body 参数组成的 JSON，`files` 字段为附件（可多个）。本接口的请求体上限单独放宽为 `max_attachment_bytes` + 2 × `max_content_bytes` + 1 MiB，反向代理的 `client_max_body_size` 需同步调大。

`test` 为 `true` 时忽略收件人、抄送和密送，只发给当前用户自己的邮箱，主题前加「[测试] 」，同样计入发送记录和频率限制。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| subject | body | string | 是 | 主题，首尾空格会被去掉 | 不超过 `max_subject_runes` 个字符 |
| format | body | string | 否 | `markdown`（默认）或 `html` | |
| content | body | string | 是 | 正文源码 | 不超过 `max_content_bytes` |
| to | body | MailAddress[] | 是 | 收件人，`test` 为 `true` 时可为空 | 与抄送、密送合计不超过 `max_recipients` |
| cc | body | MailAddress[] | 否 | 抄送 | |
| bcc | body | MailAddress[] | 否 | 密送，不写入邮件头 | |
| test | body | boolean | 否 | 只发给自己 | |
| payload | form | string | 否 | 带附件时，上述字段组成的 JSON | |
| files | form | file[] | 否 | 附件 | 不超过 `max_attachments` 个，合计不超过 `max_attachment_bytes` |

#### 请求示例

```http
POST /api/v1/mail/send
Authorization: Bearer <token>
Content-Type: application/json

{
  "subject": "周报",
  "format": "markdown",
  "content": "# 本周\n\n- 完成邮件发送",
  "to": [{"email": "alice@example.com", "name": "爱丽丝", "userId": 2}, {"email": "partner@example.com"}],
  "cc": [],
  "bcc": [{"email": "boss@example.com"}]
}
```

#### 响应

直接返回数据，`id` 为发送记录ID。

```json
{"id": 12, "msg": "已提交发送"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体或 `payload` 不是合法 JSON |
| 400 | 参数错误: 请输入邮件主题 | 主题为空 |
| 400 | 参数错误: 主题不能超过200个字符 | 主题过长 |
| 400 | 参数错误: 请输入邮件正文 | 正文为空 |
| 400 | 参数错误: 正文格式无效 | `format` 无效 |
| 400 | 参数错误: 收件人邮箱格式错误：xxx | 地址格式错误（抄送、密送同理） |
| 400 | 参数错误: 请至少添加一个收件人 | `to` 为空且不是测试邮件 |
| 400 | 参数错误: 收件人、抄送和密送合计不能超过100个（当前120个） | 超过收件人上限 |
| 400 | 参数错误: 附件不能超过10个 | 附件过多 |
| 400 | 参数错误: 附件总大小不能超过10MB | 附件过大 |
| 400 | 参数错误: 您的账号未填写有效邮箱，无法发送测试邮件 | 测试邮件但自己没有邮箱 |
| 400 | 参数错误: 未配置发件邮箱，请先在「系统设置 → 系统配置 → 发件邮箱」中配置 | 未配置发件邮箱 |
| 400 | 参数错误: 发送过于频繁，每分钟最多发送5封，请稍后再试 | 超过每分钟封数 |
| 400 | 参数错误: 每小时最多发送给500个收件人，本小时已发送480个，请稍后再试 | 超过每小时收件人数 |
| 413 | 请求体内容太长 | 超过本接口的请求体上限 |

### GET /api/v1/mail/messages

- 简介：分页查询发送记录
- 权限：登录 + API 授权；普通用户只能看到自己的记录，超级管理员可看到全部

列表不返回 `content`、`html`、`text`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按主题、收件地址或收件人名称模糊搜索 | |
| status | query | string | 否 | `sending` 发送中、`success` 成功、`partial` 部分失败、`failed` 失败 | |
| sender | query | string | 否 | 按发送人用户名或昵称模糊搜索，仅超级管理员有效 | |
| page | query | integer | 否 | 页码 | 见分页 |
| count | query | integer | 否 | 每页条数 | 见分页 |

#### 请求示例

```http
GET /api/v1/mail/messages?status=partial&page=1&count=20
Authorization: Bearer <token>
```

#### 响应

分页列表。

```json
{
  "code": 200,
  "data": [{
    "id": 12, "createdAt": "2026-09-28T10:00:00+08:00", "finishedAt": "2026-09-28T10:00:02+08:00",
    "userId": 2, "username": "alice", "nickname": "爱丽丝", "from": "noreply@example.com", "fromName": "系统通知",
    "subject": "周报", "format": "markdown", "isTest": false, "status": "partial",
    "total": 3, "successCount": 2, "failCount": 1, "error": "", "attachmentCount": 1, "attachmentSize": 2048
  }],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 20},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| from、fromName | string | 发送时的发件邮箱快照 |
| username、nickname | string | 发送人快照 |
| status | string | 部分失败指至少一个收件人成功、至少一个失败 |
| error | string | 整封邮件失败的原因（连接、登录失败等），单个收件人的原因见详情 |
| finishedAt | string | 发送完成时间，发送中为 `null` |

### GET /api/v1/mail/messages/:id

- 简介：获取发送记录详情
- 权限：登录 + API 授权；普通用户只能查看自己的记录

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 发送记录ID | > 0 |

#### 请求示例

```http
GET /api/v1/mail/messages/12
Authorization: Bearer <token>
```

#### 响应

直接返回数据，在列表字段之外增加正文、收件人和附件。`html` 为实际发出的完整文档（已清理），应放入带 `sandbox` 的 iframe 展示。收件人 `status` 为 `pending`、`success`（SMTP 服务器已接收，不代表已进入对方收件箱）或 `failed`。

```json
{
  "id": 12, "subject": "周报", "format": "markdown", "status": "partial",
  "content": "# 本周\n\n- 完成邮件发送", "html": "<!DOCTYPE html>…", "text": "本周\n\n- 完成邮件发送",
  "recipients": [
    {"id": 1, "kind": "to", "email": "alice@example.com", "name": "爱丽丝", "userId": 2, "status": "success", "error": ""},
    {"id": 2, "kind": "bcc", "email": "nobody@example.com", "name": "", "userId": 0, "status": "failed", "error": "收件人被拒绝：550 no such user"}
  ],
  "attachments": [{"id": 3, "name": "报告.pdf", "contentType": "application/pdf", "size": 2048}]
}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 发送记录不存在 | ID 不存在，或普通用户查看他人的记录 |

### GET /api/v1/mail/messages/:id/attachments/:attachmentId

- 简介：下载发送记录的附件
- 权限：登录 + API 授权；普通用户只能下载自己记录中的附件

一律以 `application/octet-stream` 下载，并带 `X-Content-Type-Options: nosniff`，避免 HTML 等附件在管理端被浏览器直接打开。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 发送记录ID | > 0 |
| attachmentId | path | integer | 是 | 附件ID | > 0 |

#### 请求示例

```http
GET /api/v1/mail/messages/12/attachments/3
Authorization: Bearer <token>
```

#### 响应

文件，`Content-Disposition: attachment; filename*=UTF-8''<URL 编码的文件名>`。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 附件ID无效 | `attachmentId` 不是正整数 |
| 404 | 记录不存在: 附件不存在 | 附件不属于该记录 |
| 404 | 记录不存在: 发送记录不存在 | 记录不存在或无权查看 |

### POST /api/v1/mail/messages/:id/resend

- 简介：重新发送邮件
- 权限：登录 + API 授权；普通用户只能重发自己的记录

按原记录实际发出的正文和附件重新发送，生成一条新的发送记录，发送人为当前用户，同样受频率限制。只重发抄送或密送地址时，第一个地址会改作收件人。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 发送记录ID | > 0 |
| onlyFailed | body | boolean | 否 | 为 `true` 时只发给上次失败的收件人 | |

#### 请求示例

```http
POST /api/v1/mail/messages/12/resend
Authorization: Bearer <token>
Content-Type: application/json

{"onlyFailed": true}
```

#### 响应

直接返回数据，`id` 为新的发送记录ID。

```json
{"id": 13, "msg": "已提交重新发送"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 该邮件仍在发送中 | 原记录还未发送完 |
| 400 | 参数错误: 没有需要重新发送的收件人 | `onlyFailed` 时没有失败的收件人 |
| 404 | 记录不存在: 发送记录不存在 | 记录不存在或无权查看 |

另见 [`POST /api/v1/mail/send`](#post-apiv1mailsend) 中发件邮箱和频率限制的错误。

### GET /api/v1/mail/drafts

- 简介：获取草稿列表
- 权限：登录 + API 授权；只返回自己的草稿

按更新时间倒序，最多 50 份，不返回 `content`。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/mail/drafts
Authorization: Bearer <token>
```

#### 响应

直接返回数组。

```json
[{"id": 1, "createdAt": "2026-09-28T09:00:00+08:00", "updatedAt": "2026-09-28T09:30:00+08:00", "subject": "周报", "format": "markdown", "to": [{"email": "alice@example.com", "name": "爱丽丝", "userId": 2}], "cc": [], "bcc": []}]
```

### GET /api/v1/mail/drafts/:id

- 简介：获取草稿详情
- 权限：登录 + API 授权；草稿只属于创建人，超级管理员也不能查看他人的草稿

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 草稿ID | > 0 |

#### 请求示例

```http
GET /api/v1/mail/drafts/1
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字段同列表并包含 `content`。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 草稿不存在 | ID 不存在或不是自己的草稿 |

### POST /api/v1/mail/drafts

- 简介：新建草稿
- 权限：登录 + API 授权

参数同 [`POST /api/v1/mail/send`](#post-apiv1mailsend) 的 JSON 字段（不含 `test`），主题、正文、收件人可以为空但不能全部为空，地址仍需格式正确。草稿不保存附件，每人最多 50 份。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| subject | body | string | 否 | 主题 | 同发送 |
| format | body | string | 否 | `markdown`（默认）或 `html` | |
| content | body | string | 否 | 正文源码 | 同发送 |
| to | body | MailAddress[] | 否 | 收件人 | 同发送 |
| cc | body | MailAddress[] | 否 | 抄送 | |
| bcc | body | MailAddress[] | 否 | 密送 | |

#### 请求示例

```http
POST /api/v1/mail/drafts
Authorization: Bearer <token>
Content-Type: application/json

{"subject": "周报", "format": "markdown", "content": "# 本周", "to": [], "cc": [], "bcc": []}
```

#### 响应

直接返回数据。

```json
{"id": 1, "updatedAt": "2026-09-28T09:30:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 草稿内容为空 | 主题、正文、收件人全部为空 |
| 400 | 参数错误: 草稿最多保存50份，请先删除不需要的草稿 | 草稿数已达上限 |

### PUT /api/v1/mail/drafts/:id

- 简介：保存草稿
- 权限：登录 + API 授权；只能修改自己的草稿

整体覆盖草稿内容，参数同 [`POST /api/v1/mail/drafts`](#post-apiv1maildrafts)，另加路径参数 `id`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 草稿ID | > 0 |

#### 请求示例

```http
PUT /api/v1/mail/drafts/1
Authorization: Bearer <token>
Content-Type: application/json

{"subject": "周报（改）", "format": "html", "content": "<p>本周</p>", "to": [], "cc": [], "bcc": []}
```

#### 响应

直接返回数据。

```json
{"id": 1, "updatedAt": "2026-09-28T09:40:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 草稿不存在 | ID 不存在或不是自己的草稿 |

### DELETE /api/v1/mail/drafts/:id

- 简介：删除草稿
- 权限：登录 + API 授权；只能删除自己的草稿

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 草稿ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/mail/drafts/1
Authorization: Bearer <token>
```

#### 响应

操作提示。

```json
{"code": 200, "msg": "删除成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 草稿不存在 | ID 不存在或不是自己的草稿 |
