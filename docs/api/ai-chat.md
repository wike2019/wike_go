# 大模型聊天

路径前缀 `/api/v1/ai-chats`，代码见 `server/controller/aiChat.go`，前端调用见 `web/src/api/aiChat.ts`，类型见 `web/src/types/aiChat.ts`。

- 对话只属于创建它的用户：按 ID 访问别人的对话一律返回「记录不存在: 对话不存在」，超级管理员也不例外。
- 回复使用「系统配置 → AI 配置」中的查询模型（接口需兼容 OpenAI 的 `/chat/completions`），单次回复最长等待 `ai_chat.timeout`（默认 5 分钟）。
- 同一对话同一时间只能有一个回复在生成；生成期间对该对话再次提问、重新生成或删除都返回「参数错误: 该对话正在生成回复」。
- 知识库问答依赖知识库服务（MySQL 与 Milvus，见 [knowledge.md](./knowledge.md)）。能选择的知识库为自己创建的、可见范围为「公开」的，超级管理员可选择全部知识库。

## 对话

### GET /api/v1/ai-chats

- 简介：获取对话列表
- 权限：登录 + API 授权；只返回当前用户自己的对话

按更新时间倒序返回最近 200 个对话，不分页。前端按 `updatedAt` 分成「今天」「昨天」「7 天内」「30 天内」「更早」（`web/src/utils/aiChat.ts`）。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/ai-chats
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {"id": 12, "title": "帮我写一首关于春天的短诗", "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:05:00+08:00"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 对话ID |
| title | string | 标题，新对话取首条提问的前 24 个字符（超出加「…」） |
| createdAt | string | 创建时间 |
| updatedAt | string | 最后一次提问或回复的时间 |

### GET /api/v1/ai-chats/meta

- 简介：获取查询模型信息
- 权限：登录 + API 授权

页面据此判断能否发送消息。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/ai-chats/meta
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{"configured": true, "model": "deepseek-chat"}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| configured | boolean | 是否已配置查询模型（接口地址不为空） |
| model | string | 查询模型名称，未配置时为空字符串 |

### PUT /api/v1/ai-chats/:id

- 简介：重命名对话
- 权限：登录 + API 授权；仅对话创建人

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 对话ID | > 0 |
| title | body | string | 是 | 新标题，首尾空格会被去掉 | 1–32 个字符 |

#### 请求示例

```http
PUT /api/v1/ai-chats/12
Authorization: Bearer <token>
Content-Type: application/json

{"title": "春天的诗"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 对话ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 对话不存在 | 对话不存在或不属于当前用户 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 400 | 参数错误: 标题不能为空 | `title` 为空或只有空格 |
| 400 | 参数错误: 标题不能超过32个字符 | `title` 超长 |

### DELETE /api/v1/ai-chats/:id

- 简介：删除对话
- 权限：登录 + API 授权；仅对话创建人

在同一事务中删除对话及其全部消息。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 对话ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/ai-chats/12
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
| 400 | 参数错误: 对话ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 对话不存在 | 对话不存在或不属于当前用户 |
| 400 | 参数错误: 该对话正在生成回复 | 对话正在生成回复 |

### GET /api/v1/ai-chats/:id/messages

- 简介：获取对话消息
- 权限：登录 + API 授权；仅对话创建人

按时间正序返回该对话最近的 500 条消息。知识库引用中的图片每次读取时重新生成签名地址（有效期见 `knowledge.image_url_ttl`，默认 2 小时）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 对话ID | > 0 |

#### 请求示例

```http
GET /api/v1/ai-chats/12/messages
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {
    "id": 33,
    "sessionId": 12,
    "role": "user",
    "content": "报销流程是什么？",
    "kbId": 3,
    "kbFilters": {"tags": ["财务"], "category": "", "appliesTo": "", "dateFrom": "", "dateTo": "", "custom": null, "docIds": null},
    "createdAt": "2026-09-28T10:00:00+08:00"
  },
  {
    "id": 34,
    "sessionId": 12,
    "role": "assistant",
    "content": "报销分三步：……[1]",
    "citations": [
      {
        "kind": "kb",
        "title": "报销制度",
        "url": "https://wiki.example.com/finance",
        "snippet": "第一步，在系统中填写报销单……",
        "kbId": 3,
        "docId": 8,
        "version": 2,
        "chunkId": 120,
        "titlePath": "报销制度 > 流程",
        "appliesTo": "2026版",
        "effectiveDate": "2026-01-01",
        "score": 0.82,
        "imageIds": [5],
        "images": [{"id": 5, "path": "/api/v1/kb/images/5", "url": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>"}]
      }
    ],
    "createdAt": "2026-09-28T10:00:05+08:00"
  }
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 消息ID |
| sessionId | integer | 对话ID |
| role | string | `user` 提问，`assistant` 回复 |
| content | string | 消息内容，回复为 Markdown |
| reasoning | string | 思考模型的思考过程，没有时省略 |
| webSearch | boolean | 记在提问上，这一问是否开启了联网搜索，未开启时省略 |
| kbId | integer | 记在提问上，这一问使用的知识库，未使用时省略 |
| kbFilters | object | 记在提问上，这一问的知识库过滤条件，结构同 [提问参数](#post-apiv1ai-chatscompletions) 中的 `kbFilters`，未使用知识库时省略 |
| citations | object[] | 记在回复上，联网搜索的网页或知识库命中的切片，没有时省略 |
| citations[].kind | string | 知识库引用为 `kb`，网页引用省略 |
| citations[].title | string | 网页标题；知识库引用为文档标题，没有时为文件名 |
| citations[].url | string | 网页地址；知识库引用为文档的来源链接（`sourceUrl`），可能为空 |
| citations[].snippet | string | 网页摘要；知识库引用为切片内容的快照，最多 300 个字符（超出加「…」） |
| citations[].kbId、docId、version、chunkId | integer | 知识库、文档、版本号、切片ID，仅知识库引用 |
| citations[].titlePath | string | 切片所在章节路径，仅知识库引用 |
| citations[].appliesTo、effectiveDate | string | 文档的适用版本、生效日期，仅知识库引用 |
| citations[].score | number | 相关度（重排序分数或向量相似度），仅知识库引用 |
| citations[].imageIds | integer[] | 切片引用的知识库图片ID |
| citations[].images | object[] | 图片地址：`id`；`path` 为交给模型的稳定地址 `/api/v1/kb/images/:id`；`url` 为带签名的访问地址，可直接用于 `<img>`，见 [`GET /api/v1/kb/images/:id`](./knowledge.md#get-apiv1kbimagesid) |
| createdAt | string | 创建时间 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 对话ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 对话不存在 | 对话不存在或不属于当前用户 |

## 知识库选项

提问时选择知识库和过滤条件所用的接口。只用于问答的角色授予这两个接口即可，不需要「知识库」分组的权限。

### GET /api/v1/ai-chats/knowledge-bases

- 简介：获取可用于问答的知识库
- 权限：登录 + API 授权；返回当前用户创建的和可见范围为「公开」的知识库，超级管理员返回全部

按 ID 倒序返回，不分页。知识库功能不可用（未启用 MySQL 或 Milvus）时返回空数组，不报错。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/ai-chats/knowledge-bases
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[{"id": 3, "name": "财务制度", "description": "报销、差旅等制度文件", "docCount": 12}]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 知识库ID |
| name | string | 名称 |
| description | string | 描述 |
| docCount | integer | 文档数（含建索引中、失败和停用的文档） |

### GET /api/v1/ai-chats/knowledge-bases/:id/options

- 简介：获取知识库的元数据筛选项
- 权限：登录 + API 授权；仅限可用于问答的知识库（创建人、超级管理员，或可见范围为「公开」）

返回该知识库中各文档生效版本已有的分类、标签、适用版本和自定义字段名，用于过滤条件的下拉框。与 [`GET /api/v1/kb/bases/:id/metadata-options`](./knowledge.md#get-apiv1kbbasesidmetadata-options) 相同。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |

#### 请求示例

```http
GET /api/v1/ai-chats/knowledge-bases/3/options
Authorization: Bearer <token>
```

#### 响应

直接返回数据，各数组已去重、去空并按字典序排列：

```json
{"categories": ["制度"], "tags": ["差旅", "财务"], "appliesTo": ["2026版"], "customKeys": ["dept"]}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| categories | string[] | 分类 |
| tags | string[] | 标签 |
| appliesTo | string[] | 适用版本 |
| customKeys | string[] | 自定义元数据字段名 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库功能未启用 | 未启用 MySQL（知识库服务未创建）。只启用 MySQL、未启用 Milvus 时本接口仍可用 |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在，或是他人的私有知识库 |

## 流式回复

### POST /api/v1/ai-chats/completions

- 简介：发送消息并流式回复
- 权限：登录 + API 授权；`sessionId` 须为当前用户的对话；`kbId` 须为可用于问答的知识库

保存提问后调用查询模型，以 SSE 流式返回回复（见 [README 流式响应](./README.md#流式响应sse)）。`sessionId` 为空或 0 时新建对话，标题取提问的前 24 个字符。

- **联网搜索**（`search: true`）：先用必应检索最后一条提问（最多取 120 个字符，返回最多 5 条），把结果附在发给模型的提问后面，并推送 `search` 事件。检索失败时仍会回答，并提示模型说明这次没有查到网页。
- **知识库问答**（`kbId` 不为 0）：与联网搜索二选一，传了 `kbId` 时 `search` 被忽略、按 `false` 保存。先按 `kbFilters` 在该知识库中检索最后一条提问，推送 `knowledge` 事件，再把命中的切片交给模型。没有命中时：知识库设为严格模式（`settings.strictMode`，默认开启）则不调用模型，直接回复固定文案「知识库中没有找到相关内容。可以换个说法再问，或联系管理员补充资料。」；宽松模式则让模型先说明资料不足再按常识回答。
- **历史**：发给模型的上下文为系统提示词加该对话最近 40 条消息，且总长度不超过 48000 个字符（最后一条总会保留）。
- **保存**：回复在流结束后保存为助手消息，客户端中途断开、模型报错或超时，已收到的部分内容也会保存（此时不推送 `done`，只推送 `error` 或什么也不推送）。回复或思考过程超过 100000 个字符时截断保存并停止生成。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| sessionId | body | integer | 否 | 追加到的对话ID；为空或 0 时新建对话 | ≥ 0 |
| content | body | string | 是 | 提问内容，首尾空格会被去掉 | 1–16000 个字符 |
| search | body | boolean | 否 | 是否联网搜索 | 默认 `false`；`kbId` 不为 0 时忽略 |
| kbId | body | integer | 否 | 使用的知识库ID，为空或 0 时不使用知识库 | 须为可用于问答的知识库 |
| kbFilters | body | object | 否 | 知识库检索的元数据过滤条件，各条件同时满足 | 仅 `kbId` 不为 0 时生效 |
| kbFilters.tags | body | string[] | 否 | 标签，命中任意一个即可 | 最多 20 个；空字符串会被去掉 |
| kbFilters.category | body | string | 否 | 分类，精确匹配 | |
| kbFilters.appliesTo | body | string | 否 | 适用版本，精确匹配 | |
| kbFilters.dateFrom | body | string | 否 | 生效日期不早于 | `YYYY-MM-DD` |
| kbFilters.dateTo | body | string | 否 | 生效日期不晚于；没有生效日期的文档会被排除 | `YYYY-MM-DD` |
| kbFilters.custom | body | object | 否 | 自定义元数据，键为字段名，值精确匹配 | 最多 20 个；键只能是字母、数字、下划线 |
| kbFilters.docIds | body | integer[] | 否 | 只在这些文档中检索 | 最多 200 个 |

`kbFilters` 的格式在开始推流后检索时才校验，不合法时以 `error` 事件返回（见下文），不会返回 JSON 错误。

#### 请求示例

```http
POST /api/v1/ai-chats/completions
Authorization: Bearer <token>
Content-Type: application/json

{"sessionId": 12, "content": "报销流程是什么？", "kbId": 3, "kbFilters": {"tags": ["财务"], "appliesTo": "2026版"}}
```

#### 响应

SSE：`Content-Type: text/event-stream`，另带 `Cache-Control: no-cache`、`Connection: keep-alive`、`X-Accel-Buffering: no`。HTTP 状态为 200，每个事件为

```text
event: <事件名>
data: <一行 JSON>

```

示例（知识库问答）：

```text
event: session
data: {"id":12,"title":"报销流程是什么？"}

event: knowledge
data: {"degraded":[],"results":[{"kind":"kb","title":"报销制度","url":"","snippet":"第一步，在系统中填写报销单……","kbId":3,"docId":8,"version":2,"chunkId":120,"titlePath":"报销制度 > 流程","score":0.82}]}

event: delta
data: {"reasoning":"用户问的是报销流程"}

event: delta
data: {"content":"报销分三步："}

: ping

event: delta
data: {"content":"……[1]"}

event: done
data: {"messageId":34}

```

#### SSE 事件

| 事件 | 何时推送 | data |
| --- | --- | --- |
| `session` | 总是第一个事件 | `{"id": 对话ID, "title": 对话标题}` |
| `search` | 开启联网搜索且未选择知识库时，检索完成后推送一次 | `{"results": 网页引用[], "message"?: string}` |
| `knowledge` | 选择了知识库时，检索完成后推送一次 | `{"results": 知识库引用[], "degraded": string[], "message"?: string}` |
| `delta` | 模型每输出一段推送一次，可能有多次 | `{"content"?: string, "reasoning"?: string}` |
| `done` | 成功结束，回复已保存 | `{"messageId": 助手消息ID}` |
| `error` | 失败结束 | `{"message": string}` |

- **`search`**：`results` 为网页引用数组，每项只有 `title`、`url`、`snippet`（结构同上文消息的 `citations[]`），最多 5 条，没有结果时为 `[]`。检索失败时 `message` 为「联网搜索失败，将仅根据已有知识回答」，此时 `results` 为 `[]`，回复中不保存引用。
- **`knowledge`**：`results` 为知识库引用数组（`kind` 为 `kb`，字段同消息的 `citations[]`，含已签名的 `images`），没有命中时为 `[]` 且 `message` 为「知识库中没有找到相关内容」。`degraded` 为本次检索的降级说明，如「全文检索不可用，只使用了向量检索」「向量检索不可用，只使用了全文检索」「重排序不可用，已按向量相似度过滤」，没有降级时为 `[]`。
- **`delta`**：`content` 为回复的增量文本，`reasoning` 为思考过程的增量文本，两者可能同时出现，为空的字段省略。客户端按到达顺序拼接。
- **`: ping`**：模型输出期间每 15 秒发送一次的 SSE 注释行，用于保持连接，客户端应忽略。
- **`error` 的 `message`**：

| message | 场景 |
| --- | --- |
| 知识库检索失败：<原因> | 知识库检索出错，如「知识库检索失败：日期格式需为 YYYY-MM-DD」「知识库检索失败：自定义字段名 "a-b" 不合法」「知识库检索失败：过滤条件过多」「知识库检索失败：请先在系统配置中启用嵌入模型」、嵌入模型与知识库绑定的不一致、向量与全文检索都失败 |
| 知识库不存在或无权访问 | 检索完成后知识库已被删除或改为私有 |
| 请求模型服务超时 | 超过 `ai_chat.timeout` |
| 回复过长，已停止生成 | 回复或思考过程超过 100000 个字符，已截断的内容仍会保存 |
| 模型未返回任何回复 | 模型正常结束但没有任何内容 |
| 模型服务返回 <HTTP 状态>：<错误信息> | 模型服务返回非 2xx，如 API Key 错误 |
| 请求模型服务失败：<原因> | 连接模型服务失败 |
| 模型响应提前结束，未收到完成标记 | 模型的流在 `[DONE]` 之前断开 |
| 其他 | 读取模型响应失败、响应格式错误、保存回复失败等，`message` 为具体错误 |

**事件顺序**：

1. `session`；
2. 联网搜索时 `search`，或知识库问答时 `knowledge`（二者不会同时出现）；
3. 零到多个 `delta`；
4. `done` 或 `error`，二者只出现一个，之后服务端关闭连接。

特殊情况：

- 知识库检索失败时，`session` 之后直接 `error`，不调用模型。
- 严格模式下没有命中：`session` → `knowledge`（带 `message`）→ 一个 `delta`（固定文案）→ `done`，不调用模型。
- 客户端断开连接后服务端停止推送，不再发送 `done` 或 `error`。
- 模型报错但已输出部分内容时，部分内容已保存为助手消息，但只推送 `error`，不推送 `messageId`。

#### 错误

以下错误在开始推流之前发生，返回普通 JSON（`Content-Type: application/json`），客户端需按 `Content-Type` 是否为 `text/event-stream` 区分。按校验顺序列出：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON，或字段类型不对 |
| 400 | 参数错误: 请输入内容 | `content` 为空或只有空格 |
| 400 | 参数错误: 内容不能超过16000个字符 | `content` 超长 |
| 400 | 参数错误: 知识库功能未启用 | 传了 `kbId`，但未启用 MySQL 或 Milvus |
| 404 | 记录不存在: 知识库不存在或无权访问 | `kbId` 不存在，或是他人的私有知识库 |
| 400 | 参数错误: 请先在系统配置中启用查询模型 | 未配置查询模型 |
| 404 | 记录不存在: 对话不存在 | `sessionId` 不存在或不属于当前用户 |
| 400 | 参数错误: 该对话正在生成回复 | 该对话已有回复在生成 |

### POST /api/v1/ai-chats/:id/regenerate

- 简介：重新生成最后一条回复
- 权限：登录 + API 授权；仅对话创建人；`kbId` 须为可用于问答的知识库

对该对话最后一条提问重新生成回复，SSE 格式、事件类型和顺序与 [`POST /api/v1/ai-chats/completions`](#post-apiv1ai-chatscompletions) 完全相同。本次的联网搜索和知识库设置由请求体决定，不沿用原提问的设置（前端传入当前开关）。

- 最后一条消息是回复时，替换这条回复；最后一条是提问（上次生成失败未保存）时，为它补一条回复。
- 生成期间原回复保留。**只有完整生成且保存成功后**，才在同一事务中删除原回复、保存新回复，并把原提问的 `webSearch`、`kbId`、`kbFilters` 更新为本次设置；模型报错、超时、回复过长或客户端断开时什么都不保存，原回复保持不变。严格模式下没有命中知识库时，固定文案同样按此规则替换原回复。
- `session` 事件中的 `title` 为对话当前标题。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 对话ID | > 0 |
| search | body | boolean | 否 | 是否联网搜索 | 默认 `false`；`kbId` 不为 0 时忽略 |
| kbId | body | integer | 否 | 使用的知识库ID | 同发送消息 |
| kbFilters | body | object | 否 | 知识库过滤条件 | 结构和约束同 [发送消息](#post-apiv1ai-chatscompletions) 的 `kbFilters` |

请求体可以为空，等同于 `{}`（不联网、不用知识库）。

#### 请求示例

```http
POST /api/v1/ai-chats/12/regenerate
Authorization: Bearer <token>
Content-Type: application/json

{"search": true}
```

#### 响应

SSE，同 [发送消息](#post-apiv1ai-chatscompletions)：

```text
event: session
data: {"id":12,"title":"春天的诗"}

event: search
data: {"results":[{"title":"示例网页","url":"https://example.com/spring","snippet":"春天是……"}]}

event: delta
data: {"content":"春风拂面……"}

event: done
data: {"messageId":36}

```

#### SSE 事件

与 [发送消息](#post-apiv1ai-chatscompletions) 相同：`session`、`search`、`knowledge`、`delta`、`done`、`error`。区别在于失败（`error` 或断开）时不保存任何内容；`done` 中的 `messageId` 是新回复的 ID，原回复的 ID 已被删除。

#### 错误

以下错误在开始推流之前发生，返回普通 JSON。按校验顺序列出：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 对话ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 对话不存在 | 对话不存在或不属于当前用户 |
| 400 | 参数错误: 请先在系统配置中启用查询模型 | 未配置查询模型 |
| 400 | 参数错误: 该对话正在生成回复 | 该对话已有回复在生成 |
| 400 | 参数错误: 没有可重新生成的提问 | 对话没有消息，或最后一条回复之前没有提问 |
| 400 | 参数错误: 请求体格式错误 | 请求体不为空但不是合法 JSON |
| 400 | 参数错误: 知识库功能未启用 | 传了 `kbId`，但未启用 MySQL 或 Milvus |
| 404 | 记录不存在: 知识库不存在或无权访问 | `kbId` 不存在，或是他人的私有知识库 |
