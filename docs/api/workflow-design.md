# 流程设计

路径前缀 `/api/v1/workflow/definitions`，代码见 `server/controller/workflow.go`、`server/workflow/`（`definition.go`、`analyze.go`、`form.go`），模型见 `server/model/workflow.go`，前端调用见 `web/src/api/workflow.ts`。

流程定义保存在核心 SQLite。定义的 `graph`（流程图）和 `form`（发起表单）是草稿，**发布**时校验并快照为不可修改的版本；已发起的申请始终按发起时的版本运行，之后修改或再次发布都不影响它们。

## 流程定义对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 流程ID |
| name | string | 名称，唯一，最多 32 个字符 |
| category | string | 分类，最多 16 个字符，未填时为「通用」 |
| description | string | 说明，最多 200 个字符 |
| icon | string | Element Plus 图标名，如 `Calendar` |
| color | string | 卡片颜色，如 `#409eff` |
| sort | integer | 排序，升序 |
| enabled | boolean | 是否可发起；未发布的流程不能启用 |
| version | integer | 最新发布的版本号，0 表示从未发布 |
| versionId | integer | 最新版本ID |
| dirty | boolean | 发布后草稿又被修改、尚未重新发布 |
| status | string | `draft` 草稿（未发布）、`published` 已发布、`disabled` 已停用 |
| running | integer | 进行中（审批中、待重新提交、异常）的申请数 |
| total | integer | 申请总数 |
| creator | string | 创建人名称 |
| createdBy / updatedBy | integer | 创建人、最后修改人用户ID |
| createdAt / updatedAt | string | 创建、更新时间 |
| graph | object | 流程图，仅详情返回，见下文 |
| form | object | 发起表单，仅详情返回，见下文 |

## 流程图

LogicFlow 的图数据：`{"nodes": [...], "edges": [...]}`。节点 `text.value` 为节点名称，`properties` 为节点配置；以 `_` 开头的属性只供前端使用，服务端忽略。

| 节点类型 | 名称 | 说明 |
| --- | --- | --- |
| `wf-start` | 开始 | 有且只有一个，只能有一条出线 |
| `wf-approve` | 审批 | 由审批人处理，只能有一条出线 |
| `wf-http` | HTTP | 自动调用接口，仅超级管理员可新增或修改 |
| `wf-script` | 脚本 | 用安全表达式计算流程变量 |
| `wf-success` / `wf-fail` | 成功 / 失败 | 结束节点，至少一个；分别使申请「已通过」「已驳回」 |
| `wf-decision` | 决策 | 至少两条出线，每条带条件，且有且只有一条默认分支 |
| `wf-parallel` / `wf-join` | 并行 / 合并 | 成对嵌套使用，合并节点等待全部分支到达 |

连线类型 `wf-flow` 参与流转；`wf-reject` 是审批节点退回目标的展示线（红色虚线），不参与流转。连线 `properties.condition` 为决策分支的条件表达式，`properties.isDefault` 标记默认分支。

**审批节点属性**

| 属性 | 类型 | 说明 |
| --- | --- | --- |
| approverType | string | `user` 指定成员、`role` 指定角色、`deptLeader` 部门负责人、`initiatorSelect` 发起人自选、`initiator` 发起人本人 |
| userIds / roleIds | integer[] | 指定成员或角色，最多 50 个 |
| deptLevel | integer | 第几级部门负责人，1–5，默认 1。从发起人所在部门逐级向上查找已设置的负责人（跳过发起人本人），不足时取最高一级 |
| mode | string | `any` 或签（默认）、`all` 会签、`sequential` 依次审批 |
| allowReject | boolean | 允许驳回（结束流程，申请变为「已驳回」） |
| returnTargets | string[] | 允许退回到的节点ID，必须是当前节点之前的审批节点 |
| allowReturnInitiator | boolean | 允许退回发起人（申请变为「待重新提交」） |
| allowTransfer / allowAddSign | boolean | 允许转交、加签 |
| timeoutHours | number | 超时时间（小时），0–720，0 为不限 |
| timeoutAction | string | 超时后 `none` 仅标记、`pass` 自动通过、`reject` 自动驳回 |
| emptyPolicy | string | 找不到审批人时 `admin` 转交超级管理员（默认）、`pass` 自动通过 |
| notify | boolean | 生成待办时向审批人发送邮件（需在系统配置中配置发件邮箱） |

`initiator` 类型的节点在发起、重新提交时自动视为「提交」；被退回到该节点时，发起人收到待办，可修改表单后重新提交。

**HTTP 节点属性**：`method`（GET/POST/PUT）、`url`（http/https）、`headers[]`（`key`、`value`，最多 10 个）、`body`（最多 4096 字节，JSON）、`timeoutSec`（1–30，默认 10）、`resultVar`（结果变量名）。`url`、`body` 和请求头的值中可用 `{{字段或变量名}}` 引用表单和流程变量。结果写入变量 `{status, ok, body}`，`body` 为解析后的 JSON 或文本，最大 1MB。服务端在每次建立连接前检查解析出的 IP，**拒绝本机、内网、链路本地和保留地址**，需要访问内网时在配置 `workflow.http_allow_hosts` 中放行主机名、IP 或网段。

**脚本节点属性**：`assignments[]`（`var` 变量名、`expr` 表达式），按顺序计算后写入流程变量，最多 20 条。

**表达式**：使用 [expr](https://expr-lang.org/) 语言，最多 500 个字符。可直接引用表单字段和流程变量（也可写 `form.xxx`、`vars.xxx`），以及 `initiator.id`、`initiator.deptId`、`initiator.name`、`initiator.dept`（发起部门名称，如 `initiator.dept == "研发部"`）。只能调用 expr 自带的纯函数，不能访问文件、网络或系统命令。发布时按表单字段类型做类型检查。

## 发起表单

`{"fields": [...]}`，最多 30 个字段：

| 属性 | 类型 | 说明 |
| --- | --- | --- |
| key | string | 字段标识，字母开头，仅含字母、数字、下划线，最多 32 个字符；不能使用 `form`、`vars`、`initiator` 等保留字 |
| label | string | 字段名称，最多 32 个字符 |
| type | string | `text` 单行文本（≤200 字）、`textarea` 多行文本（≤5000 字）、`number` 数字、`date` 日期（`YYYY-MM-DD`）、`daterange` 日期范围（`[开始, 结束]`）、`select` 下拉、`user` 人员（用户ID） |
| required | boolean | 必填 |
| placeholder | string | 提示文字 |
| options | string[] | 下拉选项，`select` 必填，最多 50 个 |
| multiple | boolean | `select`、`user` 是否多选 |
| min / max / precision | number | `number` 的取值范围和小数位数（0–4，提交时按位数四舍五入） |
| half | boolean | 在表单中占半行 |

## 校验错误

保存草稿只校验格式；发布（以及 `POST /validate`）会完整校验流程图。发布校验失败时返回：

```json
{
  "code": 400,
  "msg": "流程校验未通过：审批节点「部门审批」请选择审批人",
  "problems": [{"nodeId": "dept", "message": "审批节点「部门审批」请选择审批人"}],
  "trace_id": ""
}
```

`problems[].nodeId`、`problems[].edgeId` 指向出错的节点或连线，设计器据此高亮。常见问题：缺少或多个开始节点、没有结束节点、节点无法从开始到达或无法到达结束、连线形成环路（需要重新处理请配置退回）、决策缺少条件或默认分支、并行没有对应的合并、分支交叉、审批节点没有审批人、退回目标不在当前节点之前、表达式有误。

### GET /api/v1/workflow/definitions

- 简介：获取流程定义列表
- 权限：登录 + API 授权

返回全部流程定义（不含 `graph`、`form`），按 `sort`、`id` 升序，不分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按名称或说明模糊搜索 | |
| category | query | string | 否 | 按分类筛选 | |

#### 请求示例

```http
GET /api/v1/workflow/definitions?category=人事
Authorization: Bearer <token>
```

#### 响应

直接返回数组，字段见「流程定义对象」：

```json
[{"id": 1, "name": "请假申请", "category": "人事", "description": "员工请假", "icon": "Calendar", "color": "#409eff", "sort": 1,
  "enabled": true, "version": 2, "versionId": 7, "dirty": false, "status": "published", "running": 3, "total": 12,
  "creator": "超级管理员", "createdBy": 1, "updatedBy": 1, "createdAt": "2026-09-28T10:00:00+08:00", "updatedAt": "2026-09-28T10:00:00+08:00"}]
```

### POST /api/v1/workflow/definitions

- 简介：新建流程定义
- 权限：登录 + API 授权；非超级管理员不能包含 HTTP 节点

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 名称 | 1–32 个字符，唯一 |
| category | body | string | 否 | 分类 | ≤16 个字符 |
| description | body | string | 否 | 说明 | ≤200 个字符 |
| icon / color | body | string | 否 | 图标、颜色 | |
| sort | body | integer | 否 | 排序 | |
| graph | body | object | 否 | 流程图，未填时为「开始 → 审批 → 成功」 | ≤512KB |
| form | body | object | 否 | 发起表单 | 见「发起表单」 |

#### 请求示例

```http
POST /api/v1/workflow/definitions
Authorization: Bearer <token>
Content-Type: application/json

{"name": "出差申请", "category": "人事", "icon": "Promotion", "color": "#409eff"}
```

#### 响应

```json
{"id": 6}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 流程名称「出差申请」已存在 | 名称重复 |
| 400 | 参数错误: HTTP 节点会由服务器发起网络请求，仅超级管理员可以添加或修改 | 普通账号提交了 HTTP 节点 |

### POST /api/v1/workflow/definitions/validate

- 简介：校验流程图
- 权限：登录 + API 授权

完整校验请求中的流程图和表单，不保存。查询参数带 `id` 时，请求中未提供的 `graph` 或 `form` 取该流程已保存的草稿。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | query | integer | 否 | 流程ID | |
| graph | body | object | 否 | 流程图 | |
| form | body | object | 否 | 发起表单 | |

#### 请求示例

```http
POST /api/v1/workflow/definitions/validate?id=1
Authorization: Bearer <token>
Content-Type: application/json

{"graph": {"nodes": [], "edges": []}}
```

#### 响应

直接返回问题数组，没有问题时为 `[]`：

```json
[{"message": "缺少开始节点"}, {"message": "至少需要一个结束节点（成功或失败）"}]
```

### POST /api/v1/workflow/definitions/assistant

- 简介：AI 对话设计流程
- 权限：登录 + API 授权；非超级管理员的方案不能新增或修改 HTTP 节点

用自然语言描述需求，由系统配置中的**查询模型**在设计器当前的流程图和表单基础上修改，返回修改后的完整流程图和表单，**不保存**；前端确认后载入设计器，再按正常方式保存草稿。代码见 `server/controller/workflowAssist.go`、`server/workflow/assist.go`。

- **上下文**：每次请求都带上设计器中最新的 `graph`、`form`（包括用户手动的修改），服务端把它们转为精简结构（去掉坐标和退回展示线），连同当前的校验问题、可选角色、当前用户数据范围内的前 200 个成员，附在最后一条提问后发给模型。对话历史由前端保存，最多取最近 20 条、总长度 16000 个字符。
- **输出与校验**：模型输出完整的精简流程图（连线按起止节点识别）和可选的表单。服务端先做结构校验：JSON 格式、节点ID格式与唯一、节点类型只能是上文的 9 种、`properties` 不能有未定义的属性、连线端点存在且不重复、表单合法、非超级管理员不能改动 HTTP 节点；不通过时把问题交给模型自动修正，最多共调用 3 次。结构通过后按「发布」的规则完整校验，仍有问题时让模型修正 1 次，之后把问题随方案一起返回（`problems`），不阻止载入设计器。
- **转换**：已有节点保留坐标，已有连线（同一起止节点）保留ID；新节点放在上游节点右侧，插入到已有节点之间时右侧节点整体后移；大部分节点都是新增时整体按层级重新排布。
- **超时**：整次请求（含自动修正）不超过 `ai_chat.timeout`，默认 5 分钟。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 否 | 流程名称，供模型参考 | |
| messages | body | object[] | 是 | 对话历史，最后一条是本次提问 | 最后一条须为 `user`；超过 20 条时只取最近 20 条 |
| messages[].role | body | string | 是 | `user` 或 `assistant` | |
| messages[].content | body | string | 是 | 内容；`assistant` 为此前方案的说明，内容为空的消息被忽略 | ≤4000 个字符 |
| graph | body | object | 否 | 设计器中当前的流程图 | ≤512KB |
| form | body | object | 否 | 设计器中当前的发起表单 | 见「发起表单」 |

#### 请求示例

```http
POST /api/v1/workflow/definitions/assistant
Authorization: Bearer <token>
Content-Type: application/json

{"name": "费用报销", "messages": [{"role": "user", "content": "报销流程：部门负责人审批，金额大于1000再由财务审批"},
  {"role": "assistant", "content": "已添加金额判断和财务审批"}, {"role": "user", "content": "财务审批后加上邮件通知"}],
 "graph": {"nodes": [...], "edges": [...]}, "form": {"fields": [...]}}
```

#### 响应

参数错误时和其他接口一样返回 JSON 错误；通过后以 SSE 推送（格式见 [README 流式响应](./README.md#流式响应sse)），模型输出期间每 15 秒发送一次 `: ping` 注释行。

| 事件 | 何时推送 | data |
| --- | --- | --- |
| `delta` | 模型每输出一段推送一次，可能有多次 | `{"content"?: string, "reasoning"?: string}`，`content` 为方案 JSON 的片段，只用于显示进度 |
| `attempt` | 上一次输出未通过校验，开始自动修正 | `{"attempt": 第几次调用模型, "message": "AI 输出未通过校验，正在自动修正"}` |
| `result` | 成功结束 | 见下文 |
| `error` | 失败结束 | `{"message": string}` |

`result` 的 `graph`、`form` 格式同「流程图」「发起表单」，可直接载入设计器；`problems` 格式同「校验错误」，没有问题时为 `[]`；`attempts` 为调用模型的次数：

```text
event: delta
data: {"content":"{\"reply\":\"已在财务审批"}

event: result
data: {"reply":"已在财务审批上开启邮件通知","graph":{"nodes":[{"id":"start","type":"wf-start","x":160,"y":200,"text":"开始","properties":{}}],"edges":[]},"form":{"fields":[]},"problems":[],"attempts":1}

```

`result` 与 `error` 只出现一个，之后服务端关闭连接。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请描述要设计或修改的流程 | 没有提问，或最后一条不是 `user` |
| 400 | 参数错误: 消息角色无效 | `role` 不是 `user`、`assistant` |
| 400 | 参数错误: 单条消息不能超过4000个字符 | 消息过长 |
| 400 | 参数错误: 流程图过大 | `graph` 超过 512KB |
| 400 | 参数错误: 流程图格式错误：… / 表单格式错误：… | `graph`、`form` 不是合法的 JSON 结构 |
| 400 | 参数错误: 请先在系统配置中启用查询模型 | 未配置查询模型 |

`error` 事件的 `message`：

| message | 场景 |
| --- | --- |
| AI 输出的流程图无效：<问题>。请换个说法或把需求拆小后重试 | 3 次输出都未通过结构校验 |
| AI 输出过长，请把需求拆小后重试 | 单次输出超过 60000 个字符 |
| 请求模型服务超时 | 超过 `ai_chat.timeout` |
| 模型服务返回 <HTTP 状态>：<错误信息> / 请求模型服务失败：<原因> | 模型服务出错 |
| 校验 AI 方案失败，请稍后重试 | 校验时数据库出错 |

### GET /api/v1/workflow/definitions/:id

- 简介：获取流程定义详情
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/definitions/1
Authorization: Bearer <token>
```

#### 响应

流程定义对象，包含草稿的 `graph` 和 `form`：

```json
{"id": 1, "name": "请假申请", "status": "published", "version": 1, "dirty": false,
  "graph": {"nodes": [{"id": "start", "type": "wf-start", "x": 120, "y": 260, "text": {"value": "开始"}, "properties": {}}], "edges": []},
  "form": {"fields": [{"key": "days", "label": "请假天数", "type": "number", "required": true, "min": 0.5, "precision": 1}]}}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 记录不存在 | 流程不存在 |

### PUT /api/v1/workflow/definitions/:id

- 简介：保存流程定义草稿
- 权限：登录 + API 授权；非超级管理员不能新增或修改 HTTP 节点

保存基础信息和草稿，只校验格式。`graph`、`form` 未提供时保留原值。已发布的流程保存修改后 `dirty` 变为 `true`，需重新发布才对新申请生效。

#### 请求参数

与「新建流程定义」相同，另加路径参数 `id`。

#### 请求示例

```http
PUT /api/v1/workflow/definitions/1
Authorization: Bearer <token>
Content-Type: application/json

{"name": "请假申请", "category": "人事", "graph": {"nodes": [], "edges": []}, "form": {"fields": []}}
```

#### 响应

```json
{"id": 1, "dirty": true, "updatedAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字段标识「days」重复 | 表单设计有误 |
| 404 | 记录不存在: 记录不存在 | 流程不存在 |

### DELETE /api/v1/workflow/definitions/:id

- 简介：删除流程定义
- 权限：登录 + API 授权

同时删除全部版本。已有申请的流程不能删除，可以停用。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/workflow/definitions/6
Authorization: Bearer <token>
```

#### 响应

```json
{"code": 200, "msg": "删除成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 已有3条申请使用该流程，不能删除，可以停用 | 存在申请 |

### POST /api/v1/workflow/definitions/:id/publish

- 简介：发布流程定义
- 权限：登录 + API 授权

完整校验草稿（包括审批人、角色是否存在），通过后生成新版本并自动启用。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |
| remark | body | string | 否 | 发布说明 | ≤200 个字符 |

#### 请求示例

```http
POST /api/v1/workflow/definitions/1/publish
Authorization: Bearer <token>
Content-Type: application/json

{"remark": "增加总经理审批"}
```

#### 响应

新版本：

```json
{"id": 7, "definitionId": 1, "version": 2, "name": "请假申请", "remark": "增加总经理审批", "createdBy": 1, "createdAt": "2026-09-28T10:00:00+08:00"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 流程校验未通过：… | 校验失败，响应带 `problems`，见「校验错误」 |
| 400 | 参数错误: 流程状态已变化，请刷新后重试 | 发布过程中草稿被他人修改 |

### PUT /api/v1/workflow/definitions/:id/enabled

- 简介：启用或停用流程
- 权限：登录 + API 授权

停用后不能发起新申请，已发起的申请照常流转。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |
| enabled | body | boolean | 是 | 是否启用 | |

#### 请求示例

```http
PUT /api/v1/workflow/definitions/1/enabled
Authorization: Bearer <token>
Content-Type: application/json

{"enabled": false}
```

#### 响应

```json
{"code": 200, "msg": "保存成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 流程尚未发布，请先发布 | 启用未发布的流程 |

### POST /api/v1/workflow/definitions/:id/copy

- 简介：复制流程定义
- 权限：登录 + API 授权

复制基础信息和草稿为新的未发布流程，名称为「原名称（副本）」，重名时依次编号。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |

#### 请求示例

```http
POST /api/v1/workflow/definitions/1/copy
Authorization: Bearer <token>
```

#### 响应

```json
{"id": 8, "name": "请假申请（副本）"}
```

### GET /api/v1/workflow/definitions/:id/versions

- 简介：获取流程版本列表
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/definitions/1/versions
Authorization: Bearer <token>
```

#### 响应

按版本号降序，不含流程图：

```json
[{"id": 7, "definitionId": 1, "version": 2, "name": "请假申请", "remark": "增加总经理审批", "createdBy": 1, "creator": "超级管理员", "createdAt": "2026-09-28T10:00:00+08:00"}]
```

### GET /api/v1/workflow/definitions/versions/:id

- 简介：获取流程版本详情
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 版本ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/definitions/versions/7
Authorization: Bearer <token>
```

#### 响应

版本信息及该版本的 `graph`、`form`：

```json
{"id": 7, "definitionId": 1, "version": 2, "name": "请假申请", "remark": "", "createdBy": 1, "createdAt": "2026-09-28T10:00:00+08:00",
  "graph": {"nodes": [], "edges": []}, "form": {"fields": []}}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 记录不存在 | 版本不存在 |

### GET /api/v1/workflow/definitions/options/roles

- 简介：获取可选审批角色
- 权限：登录 + API 授权

供设计器选择「指定角色」，返回全部角色及其成员数。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/workflow/definitions/options/roles
Authorization: Bearer <token>
```

#### 响应

```json
[{"id": 3, "name": "财务", "users": 2}]
```
