# 知识库

路径前缀 `/api/v1/kb`，代码见 `server/controller/knowledge.go`，业务逻辑在 `server/knowledge/`，模型见 `server/model/knowledge.go`，前端调用见 `web/src/api/knowledge.ts`，类型见 `web/src/types/knowledge.ts`。

**依赖组件**：

- 知识库的表在业务 MySQL（`mysql`）中。**未启用 MySQL** 时知识库服务不创建，本分组全部接口（含公开的图片接口）在鉴权之后统一返回 `{"code": 400, "msg": "参数错误: 未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务", "data": null, "trace_id": ""}`（HTTP 200），各接口不再重复列出。此时上传接口的请求体上限也不放宽，仍为 `max_body_bytes`。
- **启用了 MySQL 但未启用 Milvus**（`milvus.enabled: false` 或未配置 `milvus.address`）时，只有上传（[上传文档](#post-apiv1kbbasesiddocumentspreview)、[上传新版本](#post-apiv1kbdocumentsidversions)）和 [命中测试](#post-apiv1kbbasesidsearch-test) 返回 `参数错误: 知识库不可用：未启用 Milvus 或 MySQL，请修改配置文件，将 milvus.enabled、mysql.enabled 设为 true 并填写连接信息后重启服务`；其他接口照常响应，但后台任务不会执行（重新切片、入库建索引、修改元数据、重试、删除后的清理会一直停在等待中）。
- Elasticsearch 未启用时只走向量召回；嵌入模型、图片识别模型、重排序模型在「系统配置 → AI 配置」中设置。

**归属规则**：知识库的创建人（`createdBy`）和超级管理员可以管理；可见范围为 `public` 的知识库，其他登录用户可以读取。各接口「权限」中的说法：

| 说法 | 允许的用户 | 不满足时 |
| --- | --- | --- |
| 仅知识库创建人或超级管理员 | 创建人、超级管理员 | 他人的公开知识库返回「参数错误: 只有知识库的创建人和超级管理员可以修改」；他人的私有知识库返回「记录不存在: 知识库不存在或无权访问」 |
| 知识库可读 | 创建人、超级管理员；可见范围为「公开」时所有登录用户 | 「记录不存在: 知识库不存在或无权访问」 |

文档、上传、图片按其所属的知识库判断。

**错误映射**（`kbFail`）：知识库包返回的「不存在或无权访问」（`knowledge.ErrNotFound`）统一为 `{"code": 404, "msg": "记录不存在: 知识库不存在或无权访问"}`——文档、版本、上传、草稿文件、图片不存在时也是这条消息；其他业务错误一律为 `{"code": 400, "msg": "参数错误: <原因>"}`，均为 HTTP 200。下文错误表中的 404 均指这条消息。

## 知识库

### GET /api/v1/kb/bases

- 简介：获取知识库列表
- 权限：登录 + API 授权；返回当前用户创建的和可见范围为「公开」的知识库，超级管理员返回全部

按 ID 倒序返回，不分页。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/kb/bases
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {
    "id": 3,
    "name": "财务制度",
    "description": "报销、差旅等制度文件",
    "visibility": "public",
    "createdBy": 2,
    "embeddingModel": "text-embedding-v4",
    "dimension": 1024,
    "settings": {
      "chunkMaxChars": 800, "chunkOverlap": 100, "splitLevel": 3,
      "vectorTopK": 30, "textTopK": 30, "vectorWeight": 1, "textWeight": 1,
      "vectorMinScore": 0.3, "textMinMatch": 30, "rerankEnabled": true, "rerankMinScore": 0.35,
      "relativeRatio": 0.5, "fallbackMinScore": 0.5, "topN": 5, "maxContextChars": 6000,
      "strictMode": true, "imageEnabled": true
    },
    "createdAt": "2026-09-01T10:00:00+08:00",
    "updatedAt": "2026-09-20T10:00:00+08:00",
    "docCount": 12,
    "canManage": true
  }
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 知识库ID |
| name | string | 名称 |
| description | string | 描述 |
| visibility | string | 可见范围：`private` 仅创建人和超级管理员，`public` 所有登录用户可用于问答和查看 |
| createdBy | integer | 创建人用户ID |
| embeddingModel | string | 首次建索引时绑定的嵌入模型，之前为空 |
| dimension | integer | 绑定的向量维度，首次建索引前为 0 |
| settings | object | 切片与检索参数，字段见 [新建知识库](#post-apiv1kbbases) |
| docCount | integer | 文档数（含建索引中、失败和停用的文档） |
| canManage | boolean | 当前用户能否管理（创建人或超级管理员） |

### POST /api/v1/kb/bases

- 简介：新建知识库
- 权限：登录 + API 授权；创建人为当前用户

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 名称，连续空白合并为一个空格 | 1–64 个字符 |
| description | body | string | 否 | 描述，首尾空白会被去掉 | 最多 500 个字符 |
| visibility | body | string | 否 | 可见范围 | `private`（默认）或 `public` |
| settings | body | object | 否 | 切片与检索参数；不传时使用默认值。传入时须为完整对象，未写的数字字段按 0 校验 | |
| settings.chunkMaxChars | body | integer | 是 | 单个切片的最大字符数，默认 800 | 200–4000 |
| settings.chunkOverlap | body | integer | 是 | 同一章节内相邻切片的重叠字符数，默认 100 | ≥ 0 且 < `chunkMaxChars` / 2 |
| settings.splitLevel | body | integer | 是 | 按几级及以上标题切分章节，默认 3 | 1–6 |
| settings.vectorTopK | body | integer | 是 | 向量召回条数，默认 30 | 1–200 |
| settings.textTopK | body | integer | 是 | 全文召回条数，0 为不走全文召回，默认 30 | 0–200 |
| settings.vectorWeight | body | number | 是 | RRF 融合时向量召回的权重，默认 1 | 0–10 |
| settings.textWeight | body | number | 是 | RRF 融合时全文召回的权重，默认 1 | 0–10 |
| settings.vectorMinScore | body | number | 是 | 向量相似度低于此值的召回丢弃，默认 0.3 | 0–1 |
| settings.textMinMatch | body | integer | 是 | 全文召回要求命中的查询词比例（百分比），默认 30 | 0–100 |
| settings.rerankEnabled | body | boolean | 否 | 已配置重排序模型时是否使用，默认 `true` | |
| settings.rerankMinScore | body | number | 是 | 重排序分数低于此值的丢弃，默认 0.35 | 0–1 |
| settings.relativeRatio | body | number | 是 | 低于最高分乘以此比例的丢弃，0 为不启用，默认 0.5 | 0–1 |
| settings.fallbackMinScore | body | number | 是 | 重排序不可用时，向量相似度低于此值的丢弃，默认 0.5 | 0–1 |
| settings.topN | body | integer | 是 | 最终交给模型的切片数上限，默认 5 | 1–20 |
| settings.maxContextChars | body | integer | 是 | 交给模型的资料总字符数上限，默认 6000 | 500–50000 |
| settings.strictMode | body | boolean | 否 | 严格模式：没有命中资料时直接回复未找到，不调用模型，默认 `true` | |
| settings.imageEnabled | body | boolean | 否 | 是否用视觉模型把文档中的图片转成文字，默认 `true` | |

#### 请求示例

```http
POST /api/v1/kb/bases
Authorization: Bearer <token>
Content-Type: application/json

{"name": "财务制度", "description": "报销、差旅等制度文件", "visibility": "public"}
```

#### 响应

直接返回数据，为新建的知识库，字段同 [知识库列表](#get-apiv1kbbases)，但不含 `docCount`、`canManage`：

```json
{"id": 3, "name": "财务制度", "description": "报销、差旅等制度文件", "visibility": "public", "createdBy": 2, "embeddingModel": "", "dimension": 0, "settings": {"chunkMaxChars": 800, "chunkOverlap": 100, "splitLevel": 3, "vectorTopK": 30, "textTopK": 30, "vectorWeight": 1, "textWeight": 1, "vectorMinScore": 0.3, "textMinMatch": 30, "rerankEnabled": true, "rerankMinScore": 0.35, "relativeRatio": 0.5, "fallbackMinScore": 0.5, "topN": 5, "maxContextChars": 6000, "strictMode": true, "imageEnabled": true}, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

按校验顺序，只返回第一个错误：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 400 | 参数错误: 请输入知识库名称 | `name` 为空 |
| 400 | 参数错误: 知识库名称不能超过64个字符 | `name` 超长 |
| 400 | 参数错误: 描述不能超过500个字符 | `description` 超长 |
| 400 | 参数错误: 可见范围无效 | `visibility` 不是 `private`、`public` 或空 |
| 400 | 参数错误: 切片长度需为200-4000个字符 | `settings.chunkMaxChars` 越界 |
| 400 | 参数错误: 重叠长度需小于切片长度的一半 | `settings.chunkOverlap` 越界 |
| 400 | 参数错误: 切分标题级别需为1-6 | `settings.splitLevel` 越界 |
| 400 | 参数错误: 向量召回数量需为1-200 | `settings.vectorTopK` 越界 |
| 400 | 参数错误: 全文召回数量需为0-200 | `settings.textTopK` 越界 |
| 400 | 参数错误: 融合权重需为0-10 | `settings.vectorWeight` 或 `textWeight` 越界 |
| 400 | 参数错误: 分数阈值需为0-1 | 四个分数阈值中任一越界 |
| 400 | 参数错误: 全文最少命中比例需为0-100 | `settings.textMinMatch` 越界 |
| 400 | 参数错误: 交给模型的切片数需为1-20 | `settings.topN` 越界 |
| 400 | 参数错误: 资料总长度需为500-50000个字符 | `settings.maxContextChars` 越界 |

### PUT /api/v1/kb/bases/:id

- 简介：修改知识库
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

`name`、`description`、`visibility` 整体覆盖：**`visibility` 不传或为空时会改为 `private`**。`settings` 不传时保留原设置，传入时整体替换；修改切片参数不会重新切分已入库的文档，只影响之后的上传。嵌入模型和维度不能修改。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |
| name | body | string | 是 | 名称 | 同 [新建知识库](#post-apiv1kbbases) |
| description | body | string | 否 | 描述，不传时清空 | 同新建 |
| visibility | body | string | 否 | 可见范围，不传时为 `private` | 同新建 |
| settings | body | object | 否 | 切片与检索参数，不传时不修改 | 字段和约束同新建 |

#### 请求示例

```http
PUT /api/v1/kb/bases/3
Authorization: Bearer <token>
Content-Type: application/json

{"name": "财务制度", "description": "报销、差旅等制度文件", "visibility": "private"}
```

#### 响应

直接返回数据，为修改后的知识库，字段同 [新建知识库](#post-apiv1kbbases) 的响应。

```json
{"id": 3, "name": "财务制度", "description": "报销、差旅等制度文件", "visibility": "private", "createdBy": 2, "embeddingModel": "text-embedding-v4", "dimension": 1024, "settings": {"chunkMaxChars": 800, "chunkOverlap": 100, "splitLevel": 3, "vectorTopK": 30, "textTopK": 30, "vectorWeight": 1, "textWeight": 1, "vectorMinScore": 0.3, "textMinMatch": 30, "rerankEnabled": true, "rerankMinScore": 0.35, "relativeRatio": 0.5, "fallbackMinScore": 0.5, "topN": 5, "maxContextChars": 6000, "strictMode": true, "imageEnabled": true}, "createdAt": "2026-09-01T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在，或是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 他人的公开知识库 |
| 400 | 参数错误: 请输入知识库名称 等 | 参数校验失败，消息同 [新建知识库](#post-apiv1kbbases) |

### DELETE /api/v1/kb/bases/:id

- 简介：删除知识库
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

立即删除知识库记录，之后检索和访问随即不可用；文档、向量索引、全文索引和文件由后台任务（`delete_kb`）清理。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/kb/bases/3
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
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在，或是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 他人的公开知识库 |

### GET /api/v1/kb/bases/:id/documents

- 简介：获取文档列表
- 权限：登录 + API 授权；知识库可读

按更新时间倒序分页返回。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |
| keyword | query | string | 否 | 按文件名或标题模糊搜索，首尾空格会被去掉 | |
| tag | query | string | 否 | 包含该标签（精确匹配一个标签） | |
| category | query | string | 否 | 分类，精确匹配 | |
| status | query | string | 否 | 状态筛选 | `building` 首个版本建索引中、`active` 已生效、`failed` 首个版本失败、`disabled` 已停用、`updating` 有新版本正在建索引；为空时不筛选，其他值按 `status` 字段精确匹配 |
| page | query | integer | 否 | 页码 | 见 [分页](./README.md#分页) |
| count | query | integer | 否 | 每页条数 | 见 [分页](./README.md#分页) |

#### 请求示例

```http
GET /api/v1/kb/bases/3/documents?keyword=报销&status=active&page=1&count=10
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "id": 8, "kbId": 3, "docKey": "制度/报销制度.md", "name": "制度/报销制度.md",
      "title": "报销制度", "author": "财务部", "tags": ["财务", "报销"], "category": "制度",
      "appliesTo": "2026版", "effectiveDate": "2026-01-01",
      "activeVersion": 2, "buildingVersion": 0, "status": "active", "error": "", "enabled": true,
      "chunkCount": 18, "imageCount": 2, "size": 20480,
      "createdBy": 2, "updatedBy": 2,
      "createdAt": "2026-09-01T10:00:00+08:00", "updatedAt": "2026-09-20T10:00:00+08:00"
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| docKey | string | 规范化的文件名或 zip 内相对路径（小写），同一知识库内唯一 |
| name | string | 首次上传时的文件路径 |
| title、author、tags、category、appliesTo、effectiveDate | | 生效版本（首个版本建索引中时为该版本）的元数据 |
| activeVersion | integer | 当前生效的版本号，首个版本生效前为 0 |
| buildingVersion | integer | 正在建索引的版本号，没有时为 0 |
| status | string | `building`、`active`、`failed`（首个版本建索引失败） |
| error | string | 最近一次建索引失败的原因 |
| enabled | boolean | 是否启用，停用的文档不参与检索 |
| chunkCount、imageCount | integer | 生效版本的切片数、图片数 |
| size | integer | 生效版本的正文字节数 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在或不可读 |

### GET /api/v1/kb/bases/:id/metadata-options

- 简介：获取元数据筛选项
- 权限：登录 + API 授权；知识库可读

返回该知识库各文档生效版本中已有的分类、标签、适用版本和自定义字段名（最多统计 5000 个版本），用于筛选下拉框。问答页使用 [`GET /api/v1/ai-chats/knowledge-bases/:id/options`](./ai-chat.md#get-apiv1ai-chatsknowledge-basesidoptions)，结果相同。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |

#### 请求示例

```http
GET /api/v1/kb/bases/3/metadata-options
Authorization: Bearer <token>
```

#### 响应

直接返回数据，各数组已去重、去空并按字典序排列：

```json
{"categories": ["制度"], "tags": ["差旅", "财务"], "appliesTo": ["2026版"], "customKeys": ["dept"]}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在或不可读 |

### GET /api/v1/kb/bases/:id/tasks

- 简介：获取后台任务
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

返回该知识库最近 7 天内创建的后台任务，按 ID 倒序最多 50 条，便于排查失败原因。已完成的任务 7 天后清理。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |

#### 请求示例

```http
GET /api/v1/kb/bases/3/tasks
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {"id": 51, "type": "build_version", "kbId": 3, "refId": 20, "payload": "", "status": "failed", "runAt": "2026-09-28T10:00:00+08:00", "attempts": 3, "error": "请先在系统配置中启用嵌入模型", "lockedUntil": null, "createdAt": "2026-09-28T09:50:00+08:00", "updatedAt": "2026-09-28T10:00:30+08:00"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| type | string | `parse_upload` 解析上传、`build_version` 建索引、`delete_version` 清理旧版本、`delete_doc` 删除文档、`delete_kb` 删除知识库 |
| refId | integer | 按类型分别为上传、版本、文档或知识库的 ID |
| payload | string | 任务参数 |
| status | string | `pending`、`running`、`done`、`failed` |
| runAt | string | 下次执行时间 |
| attempts | integer | 已执行次数，普通错误最多重试到 3 次 |
| error | string | 最近一次失败原因 |
| lockedUntil | string | 运行中任务的租约到期时间，没有时为 `null` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在，或是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 他人的公开知识库 |

### POST /api/v1/kb/bases/:id/search-test

- 简介：命中测试
- 权限：登录 + API 授权；知识库可读

按与大模型聊天相同的流程检索（向量与全文两路召回、回查生效版本、RRF 融合、重排序、阈值过滤），并额外返回被过滤掉的候选和原因，便于调参。每次检索写入检索日志（来源 `test`）。知识库还没有建过索引（`dimension` 为 0）时直接返回空结果。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |
| query | body | string | 是 | 检索内容，首尾空白会被去掉 | 超过 2000 个字符时截断 |
| filters | body | object | 否 | 元数据过滤条件，各条件同时满足 | |
| filters.tags | body | string[] | 否 | 标签，命中任意一个即可 | 最多 20 个 |
| filters.category | body | string | 否 | 分类，精确匹配 | |
| filters.appliesTo | body | string | 否 | 适用版本，精确匹配 | |
| filters.dateFrom | body | string | 否 | 生效日期不早于 | `YYYY-MM-DD` |
| filters.dateTo | body | string | 否 | 生效日期不晚于；没有生效日期的文档会被排除 | `YYYY-MM-DD` |
| filters.custom | body | object | 否 | 自定义元数据，值精确匹配 | 最多 20 个；键只能是字母、数字、下划线 |
| filters.docIds | body | integer[] | 否 | 只在这些文档中检索 | 最多 200 个 |

#### 请求示例

```http
POST /api/v1/kb/bases/3/search-test
Authorization: Bearer <token>
Content-Type: application/json

{"query": "出差住宿标准", "filters": {"tags": ["差旅"], "dateFrom": "2026-01-01"}}
```

#### 响应

直接返回数据：

```json
{
  "hits": [
    {
      "chunkId": 120, "docId": 8, "version": 2, "chunkType": "text",
      "titlePath": "差旅制度 > 住宿", "content": "一线城市每晚不超过……",
      "imageId": 5, "imageUrl": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>",
      "lineStart": 30, "lineEnd": 42, "docName": "差旅制度.md", "docTitle": "差旅制度",
      "tags": ["差旅"], "category": "制度", "appliesTo": "2026版", "effectiveDate": "2026-01-01",
      "sourceUrl": "https://wiki.example.com/travel", "updatedAt": "2026-09-20",
      "vectorScore": 0.71, "vectorRank": 1, "textScore": 12.3, "textRank": 2,
      "rrfScore": 0.0325, "rerankScore": 0.86, "score": 0.86
    }
  ],
  "dropped": [
    {"chunkId": 131, "docId": 9, "version": 1, "chunkType": "text", "titlePath": "", "content": "……", "lineStart": 1, "lineEnd": 5, "docName": "其他.md", "docTitle": "其他", "tags": [], "updatedAt": "2026-09-01", "vectorScore": 0.52, "vectorRank": 4, "rrfScore": 0.0156, "rerankScore": 0.12, "score": 0.12, "dropReason": "重排序分数 0.120 低于 0.35"}
  ],
  "degraded": [],
  "reranked": true,
  "costMs": 820
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| hits | object[] | 最终交给模型的切片，按 `score` 降序 |
| hits[].chunkType | string | `text` 正文、`image` 图片描述、`summary` 文档摘要 |
| hits[].imageId、imageUrl | | 切片引用的图片及其签名地址，没有时省略 |
| hits[].updatedAt | string | 文档更新日期 `YYYY-MM-DD` |
| hits[].vectorScore、vectorRank | | 向量相似度与排名，该路未召回时省略 |
| hits[].textScore、textRank | | 全文检索分数与排名，该路未召回时省略 |
| hits[].rrfScore | number | RRF 融合分数 |
| hits[].rerankScore | number | 重排序分数，未重排序时省略 |
| hits[].score | number | 最终排序分数：重排序分数，或向量相似度；只命中全文时为 0 |
| dropped | object[] | 被过滤的候选，字段同 `hits`，多出 `dropReason`；没有时省略。向量相似度过低的候选只有 `chunkId`、`vectorScore`、`dropReason` 有值 |
| degraded | string[] | 降级说明，如「全文检索不可用，只使用了向量检索」「向量检索不可用，只使用了全文检索」「重排序不可用，已按向量相似度过滤」 |
| reranked | boolean | 是否经过重排序 |
| costMs | integer | 耗时（毫秒） |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 400 | 参数错误: 知识库不可用：未启用 Milvus 或 MySQL，请修改配置文件，将 milvus.enabled、mysql.enabled 设为 true 并填写连接信息后重启服务 | 未启用 Milvus |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在或不可读 |
| 400 | 参数错误: 请输入检索内容 | `query` 为空 |
| 400 | 参数错误: 日期格式需为 YYYY-MM-DD | `dateFrom` 或 `dateTo` 格式错误 |
| 400 | 参数错误: 自定义字段名 "a-b" 不合法 | `custom` 的键含字母、数字、下划线以外的字符 |
| 400 | 参数错误: 过滤条件过多 | 标签超过 20 个、自定义字段超过 20 个或文档超过 200 个 |
| 400 | 参数错误: 请先在系统配置中启用嵌入模型 | 未配置嵌入模型 |
| 400 | 参数错误: 知识库使用的嵌入模型为 text-embedding-v3，当前系统配置为 text-embedding-v4，向量不可混用；请恢复配置，或新建知识库重新上传 | 系统更换了嵌入模型 |
| 400 | 参数错误: 知识库的向量维度为 1024，当前嵌入模型配置为 1536；请恢复配置，或新建知识库重新上传 | 系统更换了向量维度 |
| 400 | 参数错误: 向量检索失败：<原因> | 向量检索失败且没有全文检索可用 |
| 400 | 参数错误: 检索失败：<向量检索原因>；<全文检索原因> | 两路检索都失败 |

## 上传草稿

上传后先在后台解析为草稿（`KbUpload` 及其下每个 md 文件的 `KbDraftItem`），可预览切片与原文、修改元数据、调整切片参数，确认后才写入文档并建索引。上传和草稿的全部接口仅知识库创建人或超级管理员可用。未确认或已确认的上传记录在最后一次更新 24 小时后由后台清理（解析中的除外）。

### POST /api/v1/kb/bases/:id/documents/preview

- 简介：上传文档并解析预览
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

`multipart/form-data` 上传单个 md 或 zip，保存后登记解析任务并立即返回，`status` 为 `parsing`；之后轮询 [`GET /api/v1/kb/drafts/:id`](#get-apiv1kbdraftsid) 直到 `status` 变为 `ready` 或 `failed`。

- **文件类型**：`.md`、`.markdown`（不区分大小写），大小不超过 `knowledge.max_md_bytes`（默认 10 MiB）；或 `.zip`，不超过 `knowledge.max_zip_bytes`（默认 100 MiB），内含多个 md 及其引用的图片。md 须为 UTF-8 编码。
- **请求体上限**：本接口单独放宽为 `max_zip_bytes` + 1 MiB，`Content-Length` 超过时直接返回 HTTP 413「请求体内容太长」；读写超时放宽为 10 分钟。
- **zip 限制**（解析时检查，失败写入上传的 `error`）：条目数不超过 `knowledge.max_zip_entries`（默认 2000）；单个 md 不超过 `max_md_bytes`；单张图片超过 `knowledge.max_image_bytes`（默认 10 MiB）时忽略并警告；解压后总大小不超过 `knowledge.max_unzip_bytes`（默认 500 MiB）；只保留 md 和图片（png、jpg、jpeg、gif、webp、svg、bmp），其他文件忽略并警告；拒绝绝对路径、`..` 和重复路径。
- **切片参数**：`maxChars`、`overlap`、`splitLevel` 都不传（或都为 0）时使用知识库的 `settings`；否则逐项规范化，不合法的项改为默认值。
- 同名文档（`docKey` 相同）或内容与已有文档相同的文件，在草稿中标记为 `duplicate_name` / `duplicate_content`，不能入库。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 知识库ID | > 0 |
| file | form | file | 是 | md 或 zip 文件；文件名取最后一段，最长 200 个字符 | 见上文 |
| maxChars | form | integer | 否 | 单个切片的最大字符数 | 200–4000，否则为 800 |
| overlap | form | integer | 否 | 相邻切片的重叠字符数 | ≥ 0 且 < `maxChars` / 2，否则为 min(100, `maxChars` / 4) |
| splitLevel | form | integer | 否 | 按几级及以上标题切分章节 | 1–6，否则为 3 |
| note | form | string | 否 | 备注，连续空白合并为一个空格 | 超过 190 个字符时截断 |

非整数的切片参数按 0 处理。

#### 请求示例

```http
POST /api/v1/kb/bases/3/documents/preview
Authorization: Bearer <token>
Content-Type: multipart/form-data; boundary=----kb

------kb
Content-Disposition: form-data; name="file"; filename="制度.zip"
Content-Type: application/zip

<文件内容>
------kb
Content-Disposition: form-data; name="maxChars"

800
------kb
Content-Disposition: form-data; name="overlap"

100
------kb
Content-Disposition: form-data; name="splitLevel"

3
------kb--
```

#### 响应

直接返回数据，为新建的上传记录：

```json
{"id": 15, "kbId": 3, "docId": 0, "fileName": "制度.zip", "size": 1048576, "status": "parsing", "error": "", "options": {"maxChars": 800, "overlap": 100, "splitLevel": 3}, "note": "", "createdBy": 2, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 上传ID，即草稿接口中的 `:id` |
| docId | integer | 上传新版本时为目标文档，否则为 0 |
| fileName | string | 规范化后的文件名 |
| size | integer | 文件字节数 |
| status | string | `parsing` 解析中、`ready` 可预览、`failed` 解析失败、`confirmed` 已入库 |
| error | string | 解析失败的原因 |
| options | object | 实际使用的切片参数 |

#### 错误

按校验顺序：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 知识库ID无效 | `id` 不是正整数 |
| 413 | 请求体内容太长 | HTTP 413，`Content-Length` 超过 `max_zip_bytes` + 1 MiB |
| 400 | 参数错误: 文件超过大小上限 | 未提供 `Content-Length`，读取时超过请求体上限 |
| 400 | 参数错误: 请选择要上传的文件 | 缺少 `file` 字段，或不是 multipart 请求 |
| 400 | 参数错误: 知识库不可用：未启用 Milvus 或 MySQL，请修改配置文件，将 milvus.enabled、mysql.enabled 设为 true 并填写连接信息后重启服务 | 未启用 Milvus |
| 404 | 记录不存在: 知识库不存在或无权访问 | 知识库不存在，或是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 他人的公开知识库 |
| 400 | 参数错误: 只支持上传 .md 文件，或包含 md 和图片的 .zip 压缩包 | 扩展名不支持 |
| 400 | 参数错误: 文件名不能超过200个字符 | 文件名超长 |
| 400 | 参数错误: 文件超过10MB | md 超过 `max_md_bytes`（数值随配置变化） |
| 400 | 参数错误: 文件超过100MB | zip 超过 `max_zip_bytes`（数值随配置变化） |
| 400 | 参数错误: 文件内容为空 | 文件为 0 字节 |

解析阶段的失败不在本接口返回，而是写入上传的 `status: failed` 和 `error`，如「文件不是有效的 zip 压缩包」「压缩包内的文件数超过2000个」「压缩包内的路径不合法：<路径>」「压缩包内有重复的路径：<路径>」「<路径> 超过10MB」「压缩包解压后超过500MB」「压缩包内没有 md 文件」「上传的文件已丢失，请重新上传」。

### GET /api/v1/kb/drafts/:id

- 简介：获取上传解析结果
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

返回上传记录和其中每个 md 文件的解析结果（不含切片），上传后轮询此接口等待解析完成。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |

#### 请求示例

```http
GET /api/v1/kb/drafts/15
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "upload": {"id": 15, "kbId": 3, "docId": 0, "fileName": "制度.zip", "size": 1048576, "status": "ready", "error": "", "options": {"maxChars": 800, "overlap": 100, "splitLevel": 3}, "note": "", "createdBy": 2, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:20+08:00"},
  "items": [
    {
      "id": 40, "uploadId": 15, "path": "制度/报销制度.md", "docKey": "制度/报销制度.md",
      "status": "ok", "message": "", "existingDoc": 0,
      "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": {"dept": "finance"}},
      "metaErrors": {},
      "contentHash": "9f2c…", "metaHash": "1a7d…", "size": 20480,
      "images": [{"dest": "img/flow.png", "alt": "报销流程", "line": 12, "imageId": 5}],
      "warnings": ["第20行的图片 img/missing.png：压缩包中找不到图片 制度/img/missing.png"],
      "chunkCount": 18, "docId": 0, "confirmed": false
    }
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| upload | object | 上传记录，字段见 [上传文档](#post-apiv1kbbasesiddocumentspreview) |
| items | object[] | 每个 md 文件的解析结果，按 ID 升序；解析完成前为空数组 |
| items[].path | string | 文件在 zip 内的相对路径，单个 md 时为文件名 |
| items[].docKey | string | 规范化的小写路径；上传新版本时为目标文档的 `docKey` |
| items[].status | string | `ok` 可入库、`duplicate_name` 同名文档已存在、`duplicate_content` 内容与已有文档或同包内文件相同、`unchanged` 新版本与当前版本完全相同、`invalid` 编码错误、正文为空或元数据不合法、`failed` 保存失败 |
| items[].message | string | 状态说明，如「知识库中已有同名文档「报销制度.md」，如需更新请在该文档上使用「上传新版本」」 |
| items[].existingDoc | integer | 重复或未变化时对应的已有文档ID |
| items[].metadata | object | 元数据，字段见 [修改草稿元数据](#put-apiv1kbdraftsiditemsitemidmetadata) |
| items[].metaErrors | object | 元数据各字段的校验错误，键为字段名，合法时为 `{}` 或 `null` |
| items[].images | object[] | 文中每处图片引用：`dest` 原地址、`alt`、`line` 行号、`imageId`（0 表示缺失、过小或无法读取）、`reason` 原因 |
| items[].warnings | string[] | 解析警告 |
| items[].chunkCount | integer | 切片数 |
| items[].docId | integer | 确认入库后的文档ID |
| items[].confirmed | boolean | 是否已入库 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传不存在（含已取消或已清理），或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |

### GET /api/v1/kb/drafts/:id/items/:itemId/chunks

- 简介：获取草稿切片
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |
| itemId | path | integer | 是 | 草稿文件ID（`items[].id`） | > 0 |

#### 请求示例

```http
GET /api/v1/kb/drafts/15/items/40/chunks
Authorization: Bearer <token>
```

#### 响应

直接返回数据，按顺序排列；解析失败的文件为空数组：

```json
[
  {"seq": 0, "chunkType": "summary", "titlePath": "", "content": "文档摘要：……\n标签：财务", "contentHash": "c1…", "imageId": 0, "lineStart": 0, "lineEnd": 0, "charCount": 40, "oversize": false},
  {"seq": 1, "chunkType": "text", "titlePath": "报销制度 > 流程", "content": "第一步……", "contentHash": "c2…", "imageId": 0, "lineStart": 10, "lineEnd": 25, "charCount": 760, "oversize": false},
  {"seq": 2, "chunkType": "image", "titlePath": "报销制度 > 流程", "content": "[图片] 报销流程\n……", "contentHash": "c3…", "imageId": 5, "lineStart": 12, "lineEnd": 12, "charCount": 120, "oversize": false, "imageUrl": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| seq | integer | 序号 |
| chunkType | string | `text` 正文、`image` 图片描述、`summary` 文档摘要（有摘要时为第一条） |
| titlePath | string | 所在章节路径 |
| lineStart、lineEnd | integer | 在正文中的起止行号，用于高亮原文 |
| charCount | integer | 字符数 |
| oversize | boolean | 单个段落或代码块超过切片上限 |
| imageId、imageUrl | | 图片切片引用的图片及其签名地址，没有图片时 `imageUrl` 省略 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 文件ID无效 | `itemId` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传或草稿文件不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |

### GET /api/v1/kb/drafts/:id/items/:itemId/file

- 简介：获取草稿原文
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

返回 JSON，不是文件下载：`body` 为规范化后的正文（UTF-8、换行统一为 LF、已去掉 front matter），与切片的行号对应。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |
| itemId | path | integer | 是 | 草稿文件ID | > 0 |

#### 请求示例

```http
GET /api/v1/kb/drafts/15/items/40/file
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "name": "制度/报销制度.md",
  "body": "# 报销制度\n\n## 流程\n\n![报销流程](img/flow.png)\n……",
  "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": null},
  "images": [
    {"dest": "img/flow.png", "alt": "报销流程", "line": 12, "imageId": 5, "url": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>", "status": "ok", "summary": "报销审批流程图", "description": "图中展示了……", "width": 1200, "height": 800}
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| name | string | 草稿文件路径 |
| body | string | 正文；解析失败（编码错误、正文为空等）的文件为空字符串 |
| metadata | object | 草稿当前的元数据 |
| images | object[] | 图片引用，在 `items[].images` 的基础上附加：`url` 签名地址、`status`（`pending` 识别中、`ok` 已识别、`failed` 识别失败、`skipped` 未识别）、`summary` 概括、`description` 描述、`error` 失败或跳过原因、`manual` 是否人工修改过、`width`、`height`；图片缺失时这些字段省略 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 文件ID无效 | `itemId` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传或草稿文件不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |
| 400 | 参数错误: 草稿的正文已被清理 | 正文文件已被删除 |

### PUT /api/v1/kb/drafts/:id/items/:itemId/metadata

- 简介：修改草稿元数据
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

整体替换该草稿文件的元数据，重新生成摘要切片并重新检查重复。**元数据不合法不会返回失败**：校验结果写入返回的 `metaErrors`，`status` 变为 `invalid`（同名、内容重复优先），修正后再次保存即可恢复为 `ok`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |
| itemId | path | integer | 是 | 草稿文件ID | > 0 |
| title | body | string | 是 | 标题，连续空白合并 | 1–200 个字符 |
| author | body | string | 否 | 作者 | 最多 64 个字符 |
| tags | body | string[] | 否 | 标签，去掉空值，不区分大小写去重 | 最多 20 个，每个最多 32 个字符 |
| category | body | string | 否 | 分类 | 最多 64 个字符 |
| summary | body | string | 否 | 摘要，有摘要时生成摘要切片 | 最多 500 个字符 |
| sourceUrl | body | string | 否 | 来源链接 | `http://` 或 `https://` 开头，最多 512 字节 |
| appliesTo | body | string | 否 | 适用版本 | 最多 64 个字符 |
| effectiveDate | body | string | 否 | 生效日期 | `YYYY-MM-DD` |
| custom | body | object | 否 | 自定义字段，值为字符串 | 最多 20 个；键只能是字母、数字、下划线，最长 32 个字符；值最多 200 个字符 |

除 `sourceUrl`、`effectiveDate` 只去掉首尾空白外，其余文本字段都会合并连续空白、去掉换行。

#### 请求示例

```http
PUT /api/v1/kb/drafts/15/items/40/metadata
Authorization: Bearer <token>
Content-Type: application/json

{"title": "报销制度", "author": "财务部", "tags": ["财务", "报销"], "category": "制度", "summary": "员工报销的流程和标准", "sourceUrl": "https://wiki.example.com/finance", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": {"dept": "finance"}}
```

#### 响应

直接返回数据，为更新后的草稿文件，字段同 [上传解析结果](#get-apiv1kbdraftsid) 的 `items[]`：

```json
{"id": 40, "uploadId": 15, "path": "制度/报销制度.md", "docKey": "制度/报销制度.md", "status": "invalid", "message": "元数据不合法，请修改后再入库", "existingDoc": 0, "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务", "报销"], "category": "制度", "summary": "员工报销的流程和标准", "sourceUrl": "https://wiki.example.com/finance", "appliesTo": "2026版", "effectiveDate": "2026/01/01", "custom": {"dept": "finance"}}, "metaErrors": {"effectiveDate": "生效日期格式需为 YYYY-MM-DD"}, "contentHash": "9f2c…", "metaHash": "2b8e…", "size": 20480, "images": [], "warnings": [], "chunkCount": 19, "docId": 0, "confirmed": false}
```

`metaErrors` 可能的键和消息：`title`「请填写标题」「标题不能超过200个字符」；`author`「作者不能超过64个字符」；`category`「分类不能超过64个字符」；`summary`「摘要不能超过500个字符」；`appliesTo`「适用版本不能超过64个字符」；`tags`「每个标签不能超过32个字符」「标签不能超过20个」；`sourceUrl`「来源链接需为 http:// 或 https:// 开头的地址」；`effectiveDate`「生效日期格式需为 YYYY-MM-DD」；`custom`「自定义字段名只能是字母、数字、下划线，最长32个字符」「自定义字段 <键> 的值不能超过200个字符」「自定义字段不能超过20个」。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 文件ID无效 | `itemId` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传或草稿文件不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |
| 400 | 参数错误: 该文件已入库或正在解析，不能修改 | 上传不是 `ready` 状态，或该文件已入库 |
| 400 | 参数错误: 该文件解析失败，不能修改元数据 | 该文件解析失败，没有正文 |

### POST /api/v1/kb/drafts/:id/rechunk

- 简介：按新参数重新切片
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

把上传状态改回 `parsing` 并重新登记解析任务，之后轮询 [`GET /api/v1/kb/drafts/:id`](#get-apiv1kbdraftsid)。重新解析会重建全部草稿文件（`items[].id` 会变化），之前在草稿上修改的元数据不保留；已识别的图片不会重复调用视觉模型。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |
| maxChars | body | integer | 否 | 单个切片的最大字符数 | 200–4000，否则为 800 |
| overlap | body | integer | 否 | 相邻切片的重叠字符数 | ≥ 0 且 < `maxChars` / 2，否则为 min(100, `maxChars` / 4) |
| splitLevel | body | integer | 否 | 按几级及以上标题切分章节 | 1–6，否则为 3 |

请求体可以为空；为空或三项都为 0 时沿用上传当前的切片参数。

#### 请求示例

```http
POST /api/v1/kb/drafts/15/rechunk
Authorization: Bearer <token>
Content-Type: application/json

{"maxChars": 1200, "overlap": 150, "splitLevel": 2}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已开始重新解析", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体不为空但不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |
| 400 | 参数错误: 该上传已确认入库 | 上传已确认 |
| 400 | 参数错误: 正在解析，请稍后 | 上传正在解析 |

### POST /api/v1/kb/drafts/:id/confirm

- 简介：确认入库
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

把选中的草稿文件逐个写入文档（新文档或目标文档的新版本）和切片，并登记建索引任务；每个文件一个事务，互不影响。只要有一个文件入库成功，上传即变为 `confirmed`，之后不能再确认其余文件。新版本建索引成功后才切换为生效版本。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |
| itemIds | body | integer[] | 是 | 要入库的草稿文件ID；不属于该上传的 ID 被忽略 | 至少一个有效 ID |

#### 请求示例

```http
POST /api/v1/kb/drafts/15/confirm
Authorization: Bearer <token>
Content-Type: application/json

{"itemIds": [40, 41]}
```

#### 响应

直接返回数据，每个选中文件一条结果，按草稿文件 ID 升序：

```json
[
  {"itemId": 40, "path": "制度/报销制度.md", "docId": 8, "ok": true},
  {"itemId": 41, "path": "制度/差旅制度.md", "docId": 0, "ok": false, "error": "知识库中已有同名文档「差旅制度.md」，如需更新请在该文档上使用「上传新版本」"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| itemId | integer | 草稿文件ID |
| path | string | 文件路径 |
| docId | integer | 入库后的文档ID，失败时为 0 |
| ok | boolean | 是否入库成功 |
| error | string | 失败原因，成功时省略：状态不是 `ok` 时为该文件的 `message`（为空时为「该文件不能入库」）；写入时的冲突为「知识库中已有同名文档，请在该文档上使用「上传新版本」」「文档已被删除」「该文档有版本正在建索引，请稍后再试」 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |
| 400 | 参数错误: 该上传未解析完成或已入库 | 上传不是 `ready` 状态 |
| 400 | 参数错误: 请选择要入库的文件 | `itemIds` 为空，或没有一个属于该上传 |

### DELETE /api/v1/kb/drafts/:id

- 简介：取消上传
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

删除上传记录、全部草稿文件、上传的原始文件和未入库的正文。已入库的文档不受影响。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 上传ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/kb/drafts/15
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已取消", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 上传ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 上传不存在，或属于他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 属于他人的公开知识库 |
| 400 | 参数错误: 正在解析，请稍后再取消 | 上传正在解析 |

## 文档与版本

每篇文档有多个版本：上传新版本或修改元数据都会生成新版本，建索引成功后才切换为生效版本，之前的版本变为 `archived`，其切片和索引由后台清理（每篇文档保留 `knowledge.keep_versions` 个历史版本记录，默认 5）。建索引期间和失败时旧版本照常可检索。

### GET /api/v1/kb/documents/:id

- 简介：获取文档详情
- 权限：登录 + API 授权；文档所属知识库可读

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |

#### 请求示例

```http
GET /api/v1/kb/documents/8
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "document": {"id": 8, "kbId": 3, "docKey": "制度/报销制度.md", "name": "制度/报销制度.md", "title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "activeVersion": 2, "buildingVersion": 0, "status": "active", "error": "", "enabled": true, "chunkCount": 18, "imageCount": 2, "size": 20480, "createdBy": 2, "updatedBy": 2, "createdAt": "2026-09-01T10:00:00+08:00", "updatedAt": "2026-09-20T10:00:00+08:00"},
  "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "员工报销的流程和标准", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": {"dept": "finance"}},
  "versions": [
    {"id": 20, "kbId": 3, "docId": 8, "version": 2, "status": "active", "error": "", "source": "metadata", "fileName": "制度/报销制度.md", "contentHash": "9f2c…", "metaHash": "2b8e…", "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "员工报销的流程和标准", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": {"dept": "finance"}}, "images": null, "size": 20480, "chunkCount": 18, "createdBy": 2, "createdAt": "2026-09-20T09:58:00+08:00", "activatedAt": "2026-09-20T10:00:00+08:00"}
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| document | object | 文档，字段见 [文档列表](#get-apiv1kbbasesiddocuments) |
| metadata | object | 生效版本（尚无生效版本时为建索引中的版本）的完整元数据，含 `summary`、`sourceUrl`、`custom` |
| versions | object[] | 全部版本，按版本号倒序 |
| versions[].status | string | `building` 建索引中、`active` 当前版本、`archived` 已归档、`failed` 失败 |
| versions[].source | string | `upload` 上传、`metadata` 只改元数据 |
| versions[].images | null | 本接口不返回图片引用，固定为 `null`，原文和图片见 [获取版本原文](#get-apiv1kbdocumentsidversionsversionfile) |
| versions[].activatedAt | string | 生效时间，未生效过时为 `null` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库不可读 |

### DELETE /api/v1/kb/documents/:id

- 简介：删除文档
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

立即删除文档记录，检索随即不再返回；版本、切片、索引和文件由后台任务（`delete_doc`）清理。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/kb/documents/8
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
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 所属知识库是他人的公开知识库 |

### PUT /api/v1/kb/documents/:id/enabled

- 简介：启用或停用文档
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

停用的文档不参与检索，立即生效。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |
| enabled | body | boolean | 是 | `true` 启用，`false` 停用 | 不传时按 `false` 处理 |

#### 请求示例

```http
PUT /api/v1/kb/documents/8/enabled
Authorization: Bearer <token>
Content-Type: application/json

{"enabled": false}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 所属知识库是他人的公开知识库 |

### PUT /api/v1/kb/documents/:id/metadata

- 简介：修改文档元数据
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

整体替换元数据并生成一个新版本（`source` 为 `metadata`）：正文和图片沿用当前生效版本，内容不变的切片复用向量，建索引完成后生效。与草稿不同，元数据不合法时直接返回失败。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |
| title、author、tags、category、summary、sourceUrl、appliesTo、effectiveDate、custom | body | | | 元数据 | 字段、类型和约束同 [修改草稿元数据](#put-apiv1kbdraftsiditemsitemidmetadata)，`title` 必填 |

#### 请求示例

```http
PUT /api/v1/kb/documents/8/metadata
Authorization: Bearer <token>
Content-Type: application/json

{"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "员工报销的流程和标准", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": {"dept": "finance"}}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已生成新版本，建索引完成后生效", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 所属知识库是他人的公开知识库 |
| 400 | 参数错误: 请填写标题；生效日期格式需为 YYYY-MM-DD | 元数据不合法；各字段的消息同草稿的 `metaErrors`，多个时用「；」连接，顺序不固定 |
| 400 | 参数错误: 文档还没有生效的版本，请等待建索引完成 | 首个版本尚未生效 |
| 400 | 参数错误: 该文档有版本正在建索引，请稍后再试 | 已有版本在建索引 |
| 400 | 参数错误: 元数据没有变化 | 与生效版本的元数据相同 |
| 400 | 参数错误: 该文档已被其他人更新，请刷新后再试 | 并发修改 |

### POST /api/v1/kb/documents/:id/versions

- 简介：上传新版本并解析预览
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

为已有文档上传新版本，表单字段、文件类型、大小限制、请求体上限和轮询方式都同 [上传文档](#post-apiv1kbbasesiddocumentspreview)。返回的上传记录 `docId` 为该文档。

- 上传内容只能包含一个 md 文件（zip 内有多个 md 时解析失败：「上传新版本时只能包含一个 md 文件」）。
- 草稿的 `docKey` 固定为该文档的 `docKey`，文件名可以不同；新版本未写的元数据字段沿用当前生效版本（标题每次重新推断）。
- 与当前版本的内容和元数据都相同时草稿状态为 `unchanged`，不能入库；内容与知识库中其他文档相同时为 `duplicate_content`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |
| file | form | file | 是 | md 或只含一个 md 的 zip | 同上传文档 |
| maxChars | form | integer | 否 | 单个切片的最大字符数 | 同上传文档 |
| overlap | form | integer | 否 | 相邻切片的重叠字符数 | 同上传文档 |
| splitLevel | form | integer | 否 | 按几级及以上标题切分章节 | 同上传文档 |
| note | form | string | 否 | 备注 | 同上传文档 |

#### 请求示例

```http
POST /api/v1/kb/documents/8/versions
Authorization: Bearer <token>
Content-Type: multipart/form-data; boundary=----kb

------kb
Content-Disposition: form-data; name="file"; filename="报销制度.md"
Content-Type: text/markdown

<文件内容>
------kb
Content-Disposition: form-data; name="note"

2026 年修订
------kb--
```

#### 响应

直接返回数据，字段同 [上传文档](#post-apiv1kbbasesiddocumentspreview)：

```json
{"id": 16, "kbId": 3, "docId": 8, "fileName": "报销制度.md", "size": 20600, "status": "parsing", "error": "", "options": {"maxChars": 800, "overlap": 100, "splitLevel": 3}, "note": "2026 年修订", "createdBy": 2, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

除下表外，其余错误同 [上传文档](#post-apiv1kbbasesiddocumentspreview)（「知识库ID无效」除外）：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库不可读 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 所属知识库是他人的公开知识库 |
| 400 | 参数错误: 该文档有版本正在建索引，请稍后再上传新版本 | 已有版本在建索引 |

### POST /api/v1/kb/documents/:id/retry

- 简介：重试建索引
- 权限：登录 + API 授权；仅知识库创建人或超级管理员

重新为比生效版本新的、最近一次失败的版本建索引。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |

#### 请求示例

```http
POST /api/v1/kb/documents/8/retry
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已重新开始建索引", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库是他人的私有知识库 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 所属知识库是他人的公开知识库 |
| 400 | 参数错误: 该文档正在建索引 | 已有版本在建索引 |
| 400 | 参数错误: 没有需要重试的版本 | 没有比生效版本新的失败版本 |

### GET /api/v1/kb/documents/:id/versions/:version/file

- 简介：获取版本原文
- 权限：登录 + API 授权；文档所属知识库可读

返回 JSON，不是文件下载：`body` 为该版本规范化后的正文（已去掉 front matter），格式同 [获取草稿原文](#get-apiv1kbdraftsiditemsitemidfile)。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |
| version | path | integer | 是 | 版本号 | > 0 |

#### 请求示例

```http
GET /api/v1/kb/documents/8/versions/2/file
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "name": "制度/报销制度.md",
  "body": "# 报销制度\n\n## 流程\n……",
  "metadata": {"title": "报销制度", "author": "财务部", "tags": ["财务"], "category": "制度", "summary": "", "sourceUrl": "", "appliesTo": "2026版", "effectiveDate": "2026-01-01", "custom": null},
  "images": [{"dest": "img/flow.png", "alt": "报销流程", "line": 12, "imageId": 5, "url": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>", "status": "ok", "summary": "报销审批流程图", "description": "图中展示了……", "width": 1200, "height": 800}]
}
```

`name` 为该版本上传时的文件名，`metadata` 为该版本的元数据，`images` 字段同草稿原文。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 版本号无效 | `version` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档或版本不存在，或所属知识库不可读 |
| 400 | 参数错误: 该版本的原文已被清理 | 正文文件已被删除 |

### GET /api/v1/kb/documents/:id/versions/:version/chunks

- 简介：获取版本切片
- 权限：登录 + API 授权；文档所属知识库可读

按顺序返回该版本的切片。旧版本在新版本生效后切片会被清理，版本不存在或已清理时返回空数组。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 文档ID | > 0 |
| version | path | integer | 是 | 版本号 | > 0 |

#### 请求示例

```http
GET /api/v1/kb/documents/8/versions/2/chunks
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {"id": 120, "kbId": 3, "docId": 8, "version": 2, "seq": 1, "chunkType": "text", "titlePath": "报销制度 > 流程", "content": "第一步……", "contentHash": "c2…", "imageId": 0, "lineStart": 10, "lineEnd": 25, "charCount": 760, "enabled": true},
  {"id": 121, "kbId": 3, "docId": 8, "version": 2, "seq": 2, "chunkType": "image", "titlePath": "报销制度 > 流程", "content": "[图片] 报销流程\n……", "contentHash": "c3…", "imageId": 5, "lineStart": 12, "lineEnd": 12, "charCount": 120, "enabled": true, "imageUrl": "/api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 切片ID，同时是向量库和全文索引中的主键 |
| enabled | boolean | 切片是否启用 |
| 其他 | | 同 [草稿切片](#get-apiv1kbdraftsiditemsitemidchunks)（没有 `oversize`） |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 文档ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 版本号无效 | `version` 不是正整数 |
| 404 | 记录不存在: 知识库不存在或无权访问 | 文档不存在，或所属知识库不可读 |

## 图片

文档中的图片在同一知识库内按内容去重，被多篇文档引用时共用一条记录和描述。

### GET /api/v1/kb/images/:id

- 简介：查看知识库图片
- 权限：公开；凭签名链接访问，签名中的用户须能读取图片所属的知识库

`<img>` 标签无法携带 `Authorization` 头，因此本接口不校验 Token，而是校验查询参数中的签名。签名链接由服务端生成，出现在切片的 `imageUrl`、原文的 `images[].url`、命中测试的 `imageUrl` 和聊天引用的 `images[].url` 中，客户端应原样使用，不要自行拼接。签名绑定图片ID、用户ID和过期时间（生成时刻加 `knowledge.image_url_ttl`，默认 2 小时），签名密钥为 `knowledge.image_secret`，未配置时使用 `jwt_secret`。链接在有效期内与登录状态无关，退出登录后仍可访问；访问时仍会检查签名中的用户未被禁用且当前能读取该图片所属的知识库。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 图片ID | 非负整数 |
| uid | query | integer | 是 | 签名绑定的用户ID | |
| exp | query | integer | 是 | 过期时间（Unix 秒） | 不早于当前时间 |
| sig | query | string | 是 | 签名，32 位十六进制 | |

#### 请求示例

```http
GET /api/v1/kb/images/5?uid=2&exp=1790000000&sig=<签名>
```

#### 响应

文件：响应体为图片二进制。

| 响应头 | 值 |
| --- | --- |
| Content-Type | 图片类型：`image/png`、`image/jpeg`、`image/gif`、`image/webp`、`image/bmp` |
| Cache-Control | `private, max-age=3600` |
| X-Content-Type-Options | `nosniff` |
| Content-Security-Policy | `default-src 'none'; sandbox` |
| Last-Modified | 图片记录的更新时间 |

支持 `Range`（返回 206）和 `If-Modified-Since`（未修改时返回 304）。

#### 错误

失败时响应体为纯文本（`text/plain`），不是 JSON，HTTP 状态如下：

| code | msg | 场景 |
| --- | --- | --- |
| 403 | 图片链接无效或已过期 | HTTP 403；`id`、`uid`、`exp` 缺失或不是整数，签名不匹配，或已过期 |
| 403 | 无权查看该图片 | HTTP 403；签名中的用户不存在或已禁用 |
| 404 | 图片不存在 | HTTP 404；图片不存在、图片文件丢失，或签名中的用户已不能读取所属知识库 |

### PUT /api/v1/kb/images/:id

- 简介：修改图片描述
- 权限：登录 + API 授权；仅图片所属知识库的创建人或超级管理员

人工填写图片的概括和描述，图片状态改为 `ok` 并标记为人工修改（`manual`）。同一知识库中引用该图片的文档共用描述；已入库文档的切片不会随之更新，之后解析的上传才会使用新描述。传 `uploadId` 时（在上传预览中修改）会重新解析该上传以更新预览，效果同 [重新切片](#post-apiv1kbdraftsidrechunk)。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 图片ID | > 0 |
| summary | body | string | 否 | 概括，连续空白合并；为空时取描述的前 30 个字符 | 超过 60 个字符时截断 |
| description | body | string | 是 | 详细描述，首尾空白会被去掉 | 1–4000 个字符 |
| uploadId | body | integer | 否 | 需要重新解析的上传ID | 为 0 或不传时不重新解析 |

#### 请求示例

```http
PUT /api/v1/kb/images/5
Authorization: Bearer <token>
Content-Type: application/json

{"summary": "报销审批流程图", "description": "图中展示了报销从提交到打款的五个步骤……", "uploadId": 15}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 图片ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 图片不存在，或所属知识库是他人的私有知识库；传了 `uploadId` 但上传不存在 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 图片或 `uploadId` 所属的知识库是他人的公开知识库 |
| 400 | 参数错误: 请填写图片描述 | `description` 为空 |
| 400 | 参数错误: 图片描述不能超过4000个字符 | `description` 超长 |
| 400 | 参数错误: 该上传已确认入库 | `uploadId` 已确认；此时描述已保存，只是没有重新解析 |
| 400 | 参数错误: 正在解析，请稍后 | `uploadId` 正在解析；此时描述已保存，只是没有重新解析 |

### POST /api/v1/kb/images/:id/describe

- 简介：重新识别图片
- 权限：登录 + API 授权；仅图片所属知识库的创建人或超级管理员

把图片状态重置为 `pending` 并清除人工修改标记。识别在解析任务中进行：传 `uploadId` 时立即重新解析该上传并调用视觉模型；不传时只重置状态，等下次有上传引用该图片时才会识别。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 图片ID | > 0 |
| uploadId | body | integer | 否 | 需要重新解析的上传ID | 为 0 或不传时不重新解析 |

请求体可以为空。

#### 请求示例

```http
POST /api/v1/kb/images/5/describe
Authorization: Bearer <token>
Content-Type: application/json

{"uploadId": 15}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已开始重新识别", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 图片ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体不为空但不是合法 JSON |
| 404 | 记录不存在: 知识库不存在或无权访问 | 图片不存在，或所属知识库是他人的私有知识库；传了 `uploadId` 但上传不存在 |
| 400 | 参数错误: 只有知识库的创建人和超级管理员可以修改 | 图片或 `uploadId` 所属的知识库是他人的公开知识库 |
| 400 | 参数错误: 该上传已确认入库 | `uploadId` 已确认；此时状态已重置 |
| 400 | 参数错误: 正在解析，请稍后 | `uploadId` 正在解析；此时状态已重置 |
