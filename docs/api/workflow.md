# 工作流

路径前缀 `/api/v1/workflow`，代码见 `server/controller/workflow.go`、`server/workflow/`（`engine.go`、`query.go`），模型见 `server/model/workflow.go`，前端调用见 `web/src/api/workflow.ts`。

本分组用于发起申请和审批。接口本身只做 API 授权，数据按人限制：申请只有**发起人**能撤回、作废、重新提交；待办只有**当前审批人**能处理（超级管理员也不能代他人处理）；详情只有发起人、参与过该申请审批的人和超级管理员能查看。流程设计、发布见 [workflow-design.md](./workflow-design.md)，管理员查看全部申请见 [workflow-monitor.md](./workflow-monitor.md)。

## 状态

申请状态 `status`：

| 值 | 含义 |
| --- | --- |
| `running` | 审批中 |
| `approved` | 已通过（到达成功结束节点） |
| `rejected` | 已驳回（审批人驳回，或到达失败结束节点） |
| `returned` | 已退回发起人，待重新提交 |
| `withdrawn` | 发起人已撤回 |
| `canceled` | 已作废 |
| `error` | HTTP 或脚本节点执行出错，待管理员在流程监控中重试 |

待办状态：`pending` 待处理、`approved` 已同意、`rejected` 已驳回、`returned` 已退回、`transferred` 已转交、`canceled` 无需处理（或签时他人已处理、流程撤回或作废等）。

## 错误

业务错误返回 `code` 400（「参数错误: 原因」）；越权查看或处理申请返回 HTTP 403、`code` 403；记录不存在返回 404；数据库等内部错误按系统异常返回 500，不包含内部细节。

## 并发

所有推进流程的操作在服务端串行执行，并以申请的版本号做乐观锁、以待办状态做条件更新：两个审批人同时处理同一节点时只有一个生效，另一个返回「该待办已处理，请刷新」或「流程状态已变化，请刷新后重试」。

## 申请对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 申请ID |
| definitionId / versionId / version | integer | 流程ID、版本ID、版本号 |
| name / category | string | 流程名称、分类 |
| title | string | 标题，如「张三的请假申请」 |
| initiatorId / initiator | integer / string | 发起人ID、名称 |
| deptId / deptName | integer / string | 发起部门 |
| status | string | 申请状态 |
| current | string | 当前所在节点名称，多个用「、」分隔 |
| error | string | 异常原因 |
| createdAt / updatedAt / finishedAt | string | 发起、更新、结束时间，未结束时 `finishedAt` 为 null |

## 待办对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 待办ID |
| instanceId | integer | 申请ID |
| nodeId / nodeName | string | 节点 |
| assigneeId | integer | 审批人 |
| status | string | 待办状态 |
| comment | string | 审批意见 |
| dueAt | string | 超时时间，未设置时为 null |
| overdue | boolean | 待处理且已超时 |
| createdAt / handledAt | string | 生成、处理时间 |
| title / name / category / initiator | string | 所属申请的标题、流程名称、分类、发起人 |
| instanceStatus / current | string | 所属申请的状态、当前节点 |
| startedAt | string | 申请发起时间 |

### GET /api/v1/workflow/catalog

- 简介：获取可发起的流程
- 权限：登录 + API 授权

返回已发布且启用的流程，按 `sort`、`id` 升序。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/workflow/catalog
Authorization: Bearer <token>
```

#### 响应

```json
[{"id": 1, "name": "请假申请", "category": "人事", "description": "员工请假", "icon": "Calendar", "color": "#409eff", "version": 1}]
```

### GET /api/v1/workflow/catalog/:id

- 简介：获取发起表单
- 权限：登录 + API 授权

返回最新发布版本的表单、流程图、需要发起人自选审批人的节点，以及当前用户所在的部门（可选择以哪个部门发起）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 流程ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/catalog/5
Authorization: Bearer <token>
```

#### 响应

```json
{"id": 5, "name": "通用审批", "category": "通用", "description": "", "icon": "Document", "color": "#909399", "version": 1,
  "graph": {"nodes": [], "edges": []}, "form": {"fields": [{"key": "subject", "label": "事项标题", "type": "text", "required": true}]},
  "select": [{"nodeId": "pick", "name": "审批人审批"}], "depts": [{"id": 8, "name": "总部"}]}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 该流程未发布或已停用 | 流程不可发起 |
| 404 | 记录不存在: 记录不存在 | 流程不存在 |

### POST /api/v1/workflow/instances

- 简介：发起申请
- 权限：登录 + API 授权

按表单设计校验并清洗数据（未定义的字段被丢弃），然后从开始节点推进，直到遇到需要人工处理的节点。HTTP 节点在提交后于后台执行。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| definitionId | body | integer | 是 | 流程ID | 已发布且启用 |
| form | body | object | 否 | 表单数据，键为字段标识 | 见 [发起表单](./workflow-design.md#发起表单) |
| assignees | body | object | 否 | 自选审批人，键为节点ID，值为用户ID数组 | `select` 中的节点必填，最多 50 人，须为启用账号 |
| deptId | body | integer | 否 | 发起部门 | 不属于该部门时取所在的第一个部门 |

#### 请求示例

```http
POST /api/v1/workflow/instances
Authorization: Bearer <token>
Content-Type: application/json

{"definitionId": 1, "form": {"leaveType": "年假", "days": 2, "period": ["2026-10-08", "2026-10-09"], "reason": "探亲"}}
```

#### 响应

```json
{"id": 12, "title": "张三的请假申请"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请填写「请假天数」 | 必填字段为空 |
| 400 | 参数错误: 「请假天数」不能小于0.5 | 数字超出范围 |
| 400 | 参数错误: 请为「审批人审批」选择审批人 | 自选审批人为空 |
| 400 | 参数错误: 该流程未发布或已停用 | 流程不可发起 |

### GET /api/v1/workflow/instances/mine

- 简介：获取我的申请
- 权限：登录 + API 授权

当前用户发起的申请，按 ID 降序分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page / count | query | integer | 否 | 分页 | 见 README「分页」 |
| status | query | string | 否 | 申请状态 | |
| keyword | query | string | 否 | 按标题、流程名称模糊搜索，或精确匹配申请ID | |
| definitionId | query | integer | 否 | 流程ID | |

#### 请求示例

```http
GET /api/v1/workflow/instances/mine?status=running&page=1&count=10
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 元素为申请对象：

```json
{"code": 200, "data": [{"id": 12, "title": "张三的请假申请", "name": "请假申请", "status": "running", "current": "部门审批", "initiator": "张三",
  "deptName": "研发部", "createdAt": "2026-09-28T10:00:00+08:00", "finishedAt": null}],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10}, "traceId": ""}
```

### GET /api/v1/workflow/instances/:id

- 简介：获取申请详情
- 权限：登录 + API 授权；仅发起人、参与过审批的人和超级管理员

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/instances/12
Authorization: Bearer <token>
```

#### 响应

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| instance | object | 申请对象 |
| form / graph | object | 申请所用版本的表单设计和流程图 |
| data | object | 表单数据 |
| vars | object | 流程变量（脚本、HTTP 节点的结果） |
| assignees | object | 发起人自选的审批人 |
| nodeStates | object | 节点ID → `done` 已完成、`active` 进行中、`failed` 出错、`canceled` 已取消；同一节点多次执行时取最后一次，未出现的节点尚未到达 |
| doneEdges | string[] | 已经过的连线ID |
| tasks | object[] | 全部待办，另含 `assignee`（审批人名称）、`fromUser`（转交或加签人名称） |
| actions | object[] | 审批历史，按时间升序：`action`（`start` 发起、`submit` 提交、`resubmit` 重新提交、`approve` 同意、`reject` 驳回、`return` 退回、`transfer` 转交、`addSign` 加签、`withdraw` 撤回、`cancel` 作废、`auto` 自动处理、`decision` 条件判断、`script` 脚本、`http` 接口调用、`error` 异常、`retry` 重试、`timeout` 超时处理、`end` 结束）、`userName`、`nodeName`、`comment`、`toNode`（退回目标或转交对象）、`detail`、`createdAt` |
| myTasks | object[] | 当前用户在该申请中的待处理事项：`taskId`、`nodeName`、`allowReject`、`allowTransfer`、`allowAddSign`、`returnTargets[]`（可退回的节点，`__initiator__` 表示发起人）、`resubmit`（退回到发起人节点的待办，可修改表单） |
| canWithdraw / canCancel / canResubmit | boolean | 当前用户（发起人）可否撤回、作废、重新提交 |
| select | object[] | 重新提交时需要自选审批人的节点 |
| userNames | object | 用户ID → 名称，用于显示人员字段 |

```json
{"instance": {"id": 12, "title": "张三的请假申请", "status": "running", "current": "部门审批"},
  "data": {"days": 2}, "vars": {}, "nodeStates": {"start": "done", "submit": "done", "dept": "active"}, "doneEdges": ["e1", "e2"],
  "myTasks": [{"taskId": 30, "nodeId": "dept", "nodeName": "部门审批", "allowReject": true, "allowTransfer": true, "allowAddSign": false,
    "returnTargets": [{"nodeId": "submit", "name": "提交请假"}, {"nodeId": "__initiator__", "name": "发起人"}], "resubmit": false}],
  "canWithdraw": false, "canCancel": false, "canResubmit": false}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 403 | 无权查看或处理该申请 | 不是发起人、审批人或超级管理员（HTTP 状态码为 403） |
| 404 | 记录不存在: 记录不存在 | 申请不存在 |

### POST /api/v1/workflow/instances/:id/withdraw

- 简介：撤回申请
- 权限：登录 + API 授权；仅发起人

最近一次提交后还没有审批人处理过（同意、驳回、退回、转交、加签）时可以撤回，撤回后流程结束。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |
| comment | body | string | 否 | 撤回原因 | ≤500 个字符 |

#### 请求示例

```http
POST /api/v1/workflow/instances/12/withdraw
Authorization: Bearer <token>
Content-Type: application/json

{"comment": "行程取消"}
```

#### 响应

```json
{"code": 200, "msg": "已撤回", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 审批人已开始处理，不能撤回 | 最近一次提交后已有审批人处理 |
| 400 | 参数错误: 申请已退回给您，请修改后重新提交或作废 | 状态为 `returned` |
| 400 | 参数错误: 流程执行异常，不能撤回，可以作废 | 状态为 `error` |
| 400 | 参数错误: 流程已结束，不能撤回 | 已结束 |
| 400 | 参数错误: 撤回原因不能超过500个字符 | 原因过长 |
| 400 | 参数错误: 只有发起人可以撤回 | 非发起人 |

### POST /api/v1/workflow/instances/:id/cancel

- 简介：作废申请
- 权限：登录 + API 授权；仅发起人

审批中、待重新提交、异常的申请可以作废，作废后取消全部待办。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |
| comment | body | string | 否 | 作废原因 | ≤500 个字符 |

#### 请求示例

```http
POST /api/v1/workflow/instances/12/cancel
Authorization: Bearer <token>
Content-Type: application/json

{"comment": "重复提交"}
```

#### 响应

```json
{"code": 200, "msg": "已作废", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 流程已结束，不能作废 | 已结束 |
| 400 | 参数错误: 只有发起人可以作废 | 非发起人 |

### POST /api/v1/workflow/instances/:id/resubmit

- 简介：重新提交申请
- 权限：登录 + API 授权；仅发起人

被退回发起人（`returned`）的申请修改后重新提交，从开始节点重新流转，仍使用原版本。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |
| form | body | object | 是 | 完整的表单数据 | 同发起 |
| assignees | body | object | 否 | 自选审批人 | 同发起 |
| comment | body | string | 否 | 修改说明 | ≤500 个字符 |

#### 请求示例

```http
POST /api/v1/workflow/instances/12/resubmit
Authorization: Bearer <token>
Content-Type: application/json

{"form": {"leaveType": "年假", "days": 1, "period": ["2026-10-08", "2026-10-08"], "reason": "探亲"}, "comment": "已改为 1 天"}
```

#### 响应

```json
{"code": 200, "msg": "已重新提交", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 只有被退回的申请可以重新提交 | 状态不是 `returned` |

### GET /api/v1/workflow/tasks/todo

- 简介：获取待我审批
- 权限：登录 + API 授权

当前用户待处理、且申请仍在审批中的待办，按 ID 降序分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page / count | query | integer | 否 | 分页 | |
| keyword | query | string | 否 | 按标题、流程名称、节点名称模糊搜索 | |
| definitionId | query | integer | 否 | 流程ID | |

#### 请求示例

```http
GET /api/v1/workflow/tasks/todo?page=1&count=10
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 元素为待办对象：

```json
{"code": 200, "data": [{"id": 30, "instanceId": 12, "nodeId": "dept", "nodeName": "部门审批", "status": "pending", "title": "张三的请假申请",
  "name": "请假申请", "initiator": "张三", "instanceStatus": "running", "overdue": false, "createdAt": "2026-09-28T10:00:00+08:00"}],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10}, "traceId": ""}
```

### GET /api/v1/workflow/tasks/done

- 简介：获取我已审批
- 权限：登录 + API 授权

当前用户已同意、驳回、退回或转交的待办，按 ID 降序分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page / count | query | integer | 否 | 分页 | |
| status | query | string | 否 | 待办状态 | `approved`、`rejected`、`returned`、`transferred` |
| keyword | query | string | 否 | 按标题、流程名称、节点名称模糊搜索 | |

#### 请求示例

```http
GET /api/v1/workflow/tasks/done?status=approved
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 元素为待办对象。

### GET /api/v1/workflow/tasks/count

- 简介：获取待办数量
- 权限：登录 + API 授权

用于侧边栏「待我审批」的角标。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/workflow/tasks/count
Authorization: Bearer <token>
```

#### 响应

```json
{"count": 3}
```

### POST /api/v1/workflow/tasks/:id/action

- 简介：处理待办
- 权限：登录 + API 授权；仅该待办的审批人

| action | 说明 |
| --- | --- |
| `approve` | 同意。或签：取消同节点其他人的待办并继续；会签：全部同意后继续；依次：交给下一位。退回到发起人节点的待办可同时提交修改后的 `form` |
| `reject` | 驳回并结束流程，需节点允许驳回，`comment` 必填 |
| `return` | 退回，`target` 为节点的退回目标之一或 `__initiator__`（退回发起人），`comment` 必填。退回到节点时只重走受影响的分支：在并行分支内退回不影响其他分支；合并后退回到某分支内的节点时，只重走该分支，其他分支保留已完成状态 |
| `transfer` | 转交给 `userId`，需节点允许 |
| `addSign` | 加签 `userId`：或签、会签时立即增加一位审批人；依次审批时排在当前审批人之后。需节点允许 |

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 待办ID | > 0 |
| action | body | string | 是 | 操作 | 见上表 |
| comment | body | string | 否 | 审批意见 | ≤500 个字符；驳回、退回时必填 |
| target | body | string | 否 | 退回目标节点ID | `return` 时必填 |
| userId | body | integer | 否 | 转交或加签的人员 | 启用账号，不能是自己或已在本节点的审批人 |
| form | body | object | 否 | 修改后的表单 | 仅退回到发起人节点的待办 |

#### 请求示例

```http
POST /api/v1/workflow/tasks/30/action
Authorization: Bearer <token>
Content-Type: application/json

{"action": "return", "target": "submit", "comment": "请补充请假事由"}
```

#### 响应

```json
{"code": 200, "msg": "处理成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 只有当前审批人可以处理该待办 | 不是审批人 |
| 400 | 参数错误: 该待办已处理，请刷新 | 已处理或被取消 |
| 400 | 参数错误: 驳回或退回时请填写审批意见 | 缺少意见 |
| 400 | 参数错误: 退回目标无效 | `target` 不在节点的退回目标中 |
| 400 | 参数错误: 该节点不允许驳回 | 节点未开启对应操作（转交、加签同理） |
| 400 | 参数错误: 流程状态已变化，请刷新后重试 | 并发处理 |

### POST /api/v1/workflow/tasks/batch-approve

- 简介：批量通过待办
- 权限：登录 + API 授权

逐条执行「同意」，某条失败不影响其他条。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| taskIds | body | integer[] | 是 | 待办ID | 1–100 条 |
| comment | body | string | 否 | 统一的审批意见 | |

#### 请求示例

```http
POST /api/v1/workflow/tasks/batch-approve
Authorization: Bearer <token>
Content-Type: application/json

{"taskIds": [30, 31], "comment": "同意"}
```

#### 响应

每条待办的结果：

```json
[{"taskId": 30, "ok": true}, {"taskId": 31, "ok": false, "msg": "该待办已处理，请刷新"}]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请选择1-100条待办 | 数量不符 |

### GET /api/v1/workflow/options/users

- 简介：获取可选人员
- 权限：登录 + API 授权；按[数据权限](./role.md#数据权限)过滤

启用账号的精简列表（最多 500 条），用于人员字段、自选审批人、转交和加签，以及设计器中的「指定成员」。只返回当前用户数据范围内（所属部门在范围内）的账号，数据范围为「仅本人」时只返回自己；超级管理员和「全部数据」角色返回全部账号。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按用户名或昵称模糊搜索 | |

#### 请求示例

```http
GET /api/v1/workflow/options/users?keyword=张
Authorization: Bearer <token>
```

#### 响应

```json
[{"id": 6, "username": "zhangsan", "nickname": "张三"}]
```
