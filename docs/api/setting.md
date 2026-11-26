# 系统配置

路径前缀 `/api/v1/settings`，代码见 `server/controller/setting.go`，配置模型与校验见 `server/model/setting.go`，前端调用见 `web/src/api/setting.ts`，类型见 `web/src/types/setting.ts`。

- **权限**：读取接口（GET）为「登录 + API 授权」；保存和测试接口（PUT、POST）为「仅超级管理员」，普通账号即使被授予也返回 HTTP 403「仅超级管理员可维护授权、组织和系统配置」。
- **凭据不回显**：读取发件邮箱配置时 `password` 恒为空字符串，用 `hasPassword` 表示是否已设置；读取大模型配置时各模型的 `apiKey` 恒为空字符串，用 `hasApiKey` 表示是否已设置。
- **留空复用**：保存或测试时凭据留空表示沿用已保存的值，但为防止已保存的凭据被发往其他地址，连接目标改变时必须重新输入：
  - SMTP 密码：仅当 `host`、`port`、`encryption` 和实际登录账号（`username`，为空时取 `from`）都与已保存的一致时才复用；
  - API Key：仅当该模型的 `baseUrl`（规范化后）与已保存的一致时才复用。
- **操作日志**：本分组全部接口的操作日志只记录操作人、路径、状态等，请求和响应正文均记为 `[系统配置，内容不记录]`（读取历史日志详情时同样如此）。
- 每项配置整体保存，未保存过时读取接口返回默认值。

## 密码复杂度

### GET /api/v1/settings/password-policy

- 简介：获取密码复杂度配置
- 权限：登录 + API 授权

新增用户和重置密码时按此策略校验密码。未保存过时返回默认策略 `{"minLength": 8}`，其余为 `false`。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/settings/password-policy
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{"minLength": 8, "requireUpper": false, "requireLower": false, "requireDigit": false, "requireSpecial": false}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| minLength | integer | 最小长度（按字符计），最大长度固定为 32 |
| requireUpper | boolean | 需包含大写字母 |
| requireLower | boolean | 需包含小写字母 |
| requireDigit | boolean | 需包含数字 |
| requireSpecial | boolean | 需包含特殊字符（字母、数字和空白以外的字符） |

### PUT /api/v1/settings/password-policy

- 简介：保存密码复杂度配置
- 权限：仅超级管理员

只影响之后新设置的密码，不校验已有密码。不满足策略时，新增用户、重置密码返回如「参数错误: 密码需为10-32位，且包含大写字母、数字」。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| minLength | body | integer | 是 | 最小长度 | 6–32 |
| requireUpper | body | boolean | 否 | 需包含大写字母 | 省略为 `false` |
| requireLower | body | boolean | 否 | 需包含小写字母 | 省略为 `false` |
| requireDigit | body | boolean | 否 | 需包含数字 | 省略为 `false` |
| requireSpecial | body | boolean | 否 | 需包含特殊字符 | 省略为 `false` |

#### 请求示例

```http
PUT /api/v1/settings/password-policy
Authorization: Bearer <token>
Content-Type: application/json

{"minLength": 10, "requireUpper": true, "requireLower": false, "requireDigit": true, "requireSpecial": false}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 最小长度需为6-32位 | `minLength` 缺失或不在 6–32 之间 |

## 发件邮箱

发件邮箱用于新登录地点的邮箱验证码、邮件模块等。未配置（`host` 为空）时无法发送邮件，登录也不做邮箱验证。

### GET /api/v1/settings/mail

- 简介：获取发件邮箱配置
- 权限：登录 + API 授权

未保存过时返回默认配置：`port` 为 465、`encryption` 为 `ssl`，其余为空。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/settings/mail
Authorization: Bearer <token>
```

#### 响应

直接返回数据，`password` 恒为空字符串：

```json
{
  "host": "smtp.example.com",
  "port": 465,
  "encryption": "ssl",
  "from": "noreply@example.com",
  "fromName": "系统通知",
  "username": "",
  "password": "",
  "hasPassword": true
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| host | string | SMTP 服务器，为空表示未配置 |
| port | integer | 端口 |
| encryption | string | 加密方式：`ssl`（连接即加密，常用 465）、`starttls`（明文连接后升级，常用 587）、`none`（不加密，常用 25） |
| from | string | 发件邮箱 |
| fromName | string | 发件人名称 |
| username | string | SMTP 登录账号，为空时用 `from` 登录 |
| password | string | 恒为空字符串，不回显 |
| hasPassword | boolean | 是否已保存密码（授权码） |

### PUT /api/v1/settings/mail

- 简介：保存发件邮箱配置
- 权限：仅超级管理员

整体覆盖已保存的配置。除 `password` 外各字段会去掉首尾空白。`password` 留空时按上文「留空复用」规则沿用已保存的密码；请求体中的 `hasPassword` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| host | body | string | 是 | SMTP 服务器（仅主机名或 IP） | 最多 128 个字符，不能包含空格、`/`、`:` |
| port | body | integer | 是 | 端口 | 1–65535 |
| encryption | body | string | 是 | 加密方式 | `ssl`、`starttls`、`none` 之一 |
| from | body | string | 是 | 发件邮箱 | 单个邮箱地址，不带名称，最长 254 字节 |
| fromName | body | string | 否 | 发件人名称 | 最多 64 个字符 |
| username | body | string | 否 | SMTP 登录账号，为空时用 `from` | 最多 128 个字符 |
| password | body | string | 否 | 密码（授权码），不去除空白；留空沿用已保存的密码 | 最多 256 个字符 |

#### 请求示例

```http
PUT /api/v1/settings/mail
Authorization: Bearer <token>
Content-Type: application/json

{"host": "smtp.example.com", "port": 465, "encryption": "ssl", "from": "noreply@example.com", "fromName": "系统通知", "username": "", "password": "<授权码>"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 请输入SMTP服务器 | `host` 为空 |
| 400 | 参数错误: SMTP服务器格式错误 | `host` 超长或含空格、`/`、`:`（如 `smtp.example.com:465`） |
| 400 | 参数错误: 端口需为1-65535 | `port` 缺失或越界 |
| 400 | 参数错误: 加密方式无效 | `encryption` 不是 `ssl`、`starttls`、`none` |
| 400 | 参数错误: 发件邮箱格式错误 | `from` 不是合法邮箱 |
| 400 | 参数错误: 发件人名称不能超过64个字符 | `fromName` 超长 |
| 400 | 参数错误: 账号不能超过128个字符 | `username` 超长 |
| 400 | 参数错误: 密码不能超过256个字符 | `password` 超长 |
| 400 | 参数错误: 服务器、端口、加密方式或账号已改变，请重新输入邮箱密码 | `password` 留空，已保存过密码，且 `host`、`port`、`encryption` 或登录账号与已保存的不同 |

### POST /api/v1/settings/mail/test

- 简介：发送测试邮件
- 权限：仅超级管理员（测试邮件仅超级管理员可发送）

使用请求中的配置（未保存也可以）同步连接 SMTP 服务器，向 `to` 发送一封主题为「测试邮件」的邮件，正文包含 SMTP 服务器地址和发送时间。不会保存配置。`password` 留空时按「留空复用」规则与已保存的配置比较。连接、认证、投递总时长上限 12 秒，前端请求超时为 30 秒。服务器未声明 `AUTH` 扩展或密码为空时不做 SMTP 认证。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| to | body | string | 是 | 收件邮箱，首尾空白会被去掉 | 单个邮箱地址 |
| host、port、encryption、from、fromName、username、password | body | | | 发件邮箱配置 | 同 [`PUT /api/v1/settings/mail`](#put-apiv1settingsmail) |

#### 请求示例

```http
POST /api/v1/settings/mail/test
Authorization: Bearer <token>
Content-Type: application/json

{"host": "smtp.example.com", "port": 465, "encryption": "ssl", "from": "noreply@example.com", "fromName": "系统通知", "username": "", "password": "", "to": "admin@example.com"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "测试邮件已发送，请查收", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 收件邮箱格式错误 | `to` 不是合法邮箱（先于配置校验） |
| 400 | 参数错误: 服务器、端口、加密方式或账号已改变，请重新输入邮箱密码 | 同保存接口 |
| 400 | 参数错误: 连接SMTP服务器失败：… | 无法连接或 TLS 握手失败 |
| 400 | 参数错误: SMTP服务器不支持STARTTLS，请更换加密方式 | `encryption` 为 `starttls` 但服务器不支持 |
| 400 | 参数错误: 登录失败，请检查账号和密码（授权码）：… | SMTP 认证失败 |
| 400 | 参数错误: 发件人被拒绝：… | 服务器拒绝 `from` |
| 400 | 参数错误: 收件人 admin@example.com 被拒绝：… | 服务器拒绝收件人 |
| 400 | 参数错误: 发送失败：… | 发送邮件内容时出错 |

配置字段的校验错误同 [`PUT /api/v1/settings/mail`](#put-apiv1settingsmail)。SMTP 相关错误的 `…` 为服务器或网络返回的原始错误。

## 大模型

大模型配置分四项，均为兼容 OpenAI 接口的模型服务，某项全部留空表示不启用：

| 键 | 名称 | 用途 |
| --- | --- | --- |
| chat | 查询模型 | 大模型聊天、知识库问答 |
| embedding | 嵌入模型 | 生成文本向量（知识库） |
| vision | 视觉模型 | 把知识库文档中的图片转成文字 |
| rerank | 重排序模型 | 对知识库召回结果重新排序 |

### GET /api/v1/settings/ai

- 简介：获取大模型配置
- 权限：登录 + API 授权

未保存过时各项均为空（未启用）。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/settings/ai
Authorization: Bearer <token>
```

#### 响应

直接返回数据，各项 `apiKey` 恒为空字符串：

```json
{
  "chat": {"baseUrl": "https://api.example.com/v1", "apiKey": "", "model": "gpt-4o-mini", "hasApiKey": true},
  "embedding": {"baseUrl": "https://api.example.com/v1", "apiKey": "", "model": "text-embedding-3-small", "dimensions": 0, "hasApiKey": true},
  "vision": {"baseUrl": "", "apiKey": "", "model": "", "hasApiKey": false},
  "rerank": {"baseUrl": "", "apiKey": "", "model": "", "hasApiKey": false}
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| chat.baseUrl | string | 接口地址，如 `https://api.openai.com/v1`，为空表示未启用 |
| chat.apiKey | string | 恒为空字符串，不回显 |
| chat.model | string | 模型名称 |
| chat.hasApiKey | boolean | 是否已保存 API Key |
| embedding.dimensions | integer | 向量维度，0 表示使用模型默认维度 |

`embedding`、`vision`、`rerank` 的 `baseUrl`、`apiKey`、`model`、`hasApiKey` 含义同 `chat`；只有 `embedding` 有 `dimensions`。

### PUT /api/v1/settings/ai

- 简介：保存大模型配置
- 权限：仅超级管理员

整体覆盖已保存的配置：请求体中省略或全部留空的项即不启用，其已保存的 API Key 也随之丢弃。各字段会去掉首尾空白，`baseUrl` 还会去掉末尾的 `/`。某项 `apiKey` 留空时按上文「留空复用」规则沿用该项已保存的 Key（本地 Ollama 等可不设置 Key）。请求体中的 `hasApiKey` 会被忽略。

校验按 `chat`、`embedding`、`vision`、`rerank` 的顺序进行，返回首个错误。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| chat | body | object | 否 | 查询模型，省略或各字段均为空表示不启用 | |
| chat.baseUrl | body | string | 启用时必填 | 接口地址 | `http://` 或 `https://` 开头，需有主机名，不能带用户信息、查询参数和 `#`，最长 256 字节 |
| chat.model | body | string | 启用时必填 | 模型名称 | 最多 128 个字符 |
| chat.apiKey | body | string | 否 | API Key，留空沿用已保存的 Key | 最长 512 字节 |
| embedding | body | object | 否 | 嵌入模型，字段同 `chat` | 同 `chat` |
| embedding.dimensions | body | integer | 否 | 向量维度，0 表示模型默认 | 0–16384 |
| vision | body | object | 否 | 视觉模型，字段同 `chat` | 同 `chat` |
| rerank | body | object | 否 | 重排序模型，字段同 `chat` | 同 `chat` |

#### 请求示例

```http
PUT /api/v1/settings/ai
Authorization: Bearer <token>
Content-Type: application/json

{
  "chat": {"baseUrl": "https://api.example.com/v1", "apiKey": "", "model": "gpt-4o-mini"},
  "embedding": {"baseUrl": "https://api.example.com/v1", "apiKey": "<API Key>", "model": "text-embedding-3-small", "dimensions": 0},
  "vision": {"baseUrl": "", "apiKey": "", "model": ""},
  "rerank": {"baseUrl": "", "apiKey": "", "model": ""}
}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

`msg` 中的「查询模型」可能为「嵌入模型」「视觉模型」「重排序模型」，对应出错的项：

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 查询模型：请输入接口地址 | 填了 `model`、`apiKey`（或 `embedding.dimensions`）但 `baseUrl` 为空 |
| 400 | 参数错误: 查询模型：接口地址格式错误，需为 http:// 或 https:// 开头的地址 | `baseUrl` 不符合约束 |
| 400 | 参数错误: 查询模型：请输入模型名称 | `model` 为空 |
| 400 | 参数错误: 查询模型：模型名称不能超过128个字符 | `model` 超长 |
| 400 | 参数错误: 查询模型：API Key 不能超过512个字符 | `apiKey` 超过 512 字节 |
| 400 | 参数错误: 嵌入模型：向量维度需为0-16384 | `embedding.dimensions` 越界 |
| 400 | 参数错误: 查询模型的接口地址已改变，请重新输入 API Key | 该项 `apiKey` 留空、已保存过 Key，且 `baseUrl` 与已保存的不同 |

### POST /api/v1/settings/ai/test

- 简介：测试大模型连接
- 权限：仅超级管理员

使用请求中的配置（未保存也可以）调用一次指定模型，不会保存配置。`config.apiKey` 留空时按「留空复用」规则与 `target` 对应项已保存的配置比较。服务端调用超时 25 秒，前端请求超时为 90 秒。

各测试对象的调用方式：

| target | 调用 | 成功时的 `msg` |
| --- | --- | --- |
| chat | `POST {baseUrl}/chat/completions`，发送「你好，请简短回复“连接成功”」 | `连接成功，模型回复：<回复，最多 100 个字符，超出以 … 结尾>` |
| vision | 同上，附带一张 64×64 的纯红色 PNG，询问图片颜色 | 同 chat |
| rerank | 调用重排序接口，对两段固定文本排序 | `连接成功，最相关的是第<N>条，分数 <三位小数>` |
| embedding | `POST {baseUrl}/embeddings`，输入「连接测试」 | `连接成功，向量维度：<N>` |

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| target | body | string | 是 | 测试对象 | `chat`、`embedding`、`vision`、`rerank` 之一 |
| config | body | object | 是 | 模型配置 | |
| config.baseUrl | body | string | 是 | 接口地址 | 同 [`PUT /api/v1/settings/ai`](#put-apiv1settingsai) |
| config.model | body | string | 是 | 模型名称 | 最多 128 个字符 |
| config.apiKey | body | string | 否 | API Key，留空沿用该项已保存的 Key | 最长 512 字节 |
| config.dimensions | body | integer | 否 | 向量维度，仅 `target` 为 `embedding` 时生效；非 0 时校验返回的维度 | 0–16384 |

#### 请求示例

```http
POST /api/v1/settings/ai/test
Authorization: Bearer <token>
Content-Type: application/json

{"target": "chat", "config": {"baseUrl": "https://api.example.com/v1", "apiKey": "", "model": "gpt-4o-mini"}}
```

#### 响应

操作提示，`msg` 为测试结果描述：

```json
{"code": 200, "msg": "连接成功，模型回复：连接成功", "traceId": ""}
```

#### 错误

与保存接口不同，配置校验错误的 `msg` 不带「查询模型：」等前缀；模型服务返回的错误原样放在 `参数错误: ` 之后。

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 测试对象无效 | `target` 不是四者之一 |
| 400 | 参数错误: 请输入接口地址 | `config.baseUrl` 为空（包括 `config` 为空对象） |
| 400 | 参数错误: 接口地址格式错误，需为 http:// 或 https:// 开头的地址 | `config.baseUrl` 不符合约束 |
| 400 | 参数错误: 请输入模型名称 | `config.model` 为空 |
| 400 | 参数错误: 向量维度需为0-16384 | `target` 为 `embedding` 且 `config.dimensions` 越界 |
| 400 | 参数错误: 查询模型的接口地址已改变，请重新输入 API Key | `config.apiKey` 留空、该项已保存过 Key，且 `baseUrl` 与已保存的不同；「查询模型」随 `target` 变化 |
| 400 | 参数错误: 模型服务返回 401 Unauthorized：Incorrect API key provided | 模型服务返回非 2xx，冒号后为服务返回的错误信息 |
| 400 | 参数错误: 请求模型服务超时 | 超过 25 秒未完成 |
| 400 | 参数错误: 重排序模型返回的数据无效 | rerank 返回的下标越界、重复或缺少分数 |
| 400 | 参数错误: 请求模型服务失败：… | 网络错误 |
| 400 | 参数错误: 模型服务响应格式错误，请确认接口地址兼容 OpenAI：… | 响应不是预期的 JSON |
| 400 | 参数错误: 模型未返回任何回复 | chat、vision 没有回复内容 |
| 400 | 参数错误: 模型未返回排序结果 | rerank 返回空结果 |
| 400 | 参数错误: 模型返回的向量维度为3，与配置的8不一致 | embedding 设置了 `dimensions` 但返回维度不同 |
