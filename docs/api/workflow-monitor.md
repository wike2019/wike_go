# 流程监控

路径前缀 `/api/v1/workflow/monitor`，代码见 `server/controller/workflow.go`、`server/workflow/`，前端调用见 `web/src/api/workflow.ts`。

供管理员查看全部申请、强制作废和重试异常节点。受角色[数据权限](./role.md#数据权限)约束：按**发起人所属部门**过滤，数据范围为「仅本人」时只能看到自己发起的申请；超级管理员不受限制。按 ID 操作的接口先校验申请在数据范围内。申请对象、详情字段见 [workflow.md](./workflow.md)。

### GET /api/v1/workflow/monitor/instances

- 简介：获取全部申请
- 权限：登录 + API 授权；按数据权限过滤

按 ID 降序分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page / count | query | integer | 否 | 分页 | 见 README「分页」 |
| status | query | string | 否 | 申请状态 | |
| keyword | query | string | 否 | 按标题、流程名称模糊搜索，或精确匹配申请ID | |
| definitionId | query | integer | 否 | 流程ID | |

#### 请求示例

```http
GET /api/v1/workflow/monitor/instances?status=error
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 元素为申请对象：

```json
{"code": 200, "data": [{"id": 15, "title": "李四的采购申请", "name": "采购申请", "status": "error", "current": "查询库存",
  "error": "「查询库存」执行失败：请求超时（10秒）", "initiator": "李四", "deptName": "行政部", "createdAt": "2026-09-28T10:00:00+08:00"}],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10}, "traceId": ""}
```

### GET /api/v1/workflow/monitor/instances/:id

- 简介：查看申请详情
- 权限：登录 + API 授权；申请须在数据范围内

响应与 [`GET /api/v1/workflow/instances/:id`](./workflow.md) 相同；只有当前用户本人是审批人时 `myTasks` 才有内容。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |

#### 请求示例

```http
GET /api/v1/workflow/monitor/instances/15
Authorization: Bearer <token>
```

#### 响应

见 workflow.md「获取申请详情」。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 申请不存在或不在您的数据范围内 | ID 不存在或超出数据范围 |

### POST /api/v1/workflow/monitor/instances/:id/cancel

- 简介：强制作废申请
- 权限：登录 + API 授权；申请须在数据范围内

作废审批中、待重新提交或异常的申请，历史中记为「管理员强制作废」。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |
| comment | body | string | 否 | 作废原因 | ≤500 个字符 |

#### 请求示例

```http
POST /api/v1/workflow/monitor/instances/15/cancel
Authorization: Bearer <token>
Content-Type: application/json

{"comment": "流程配置有误，作废后重新发起"}
```

#### 响应

```json
{"code": 200, "msg": "已作废", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 流程已结束，不能作废 | 已结束 |
| 404 | 记录不存在: 申请不存在或不在您的数据范围内 | ID 不存在或超出数据范围 |

### POST /api/v1/workflow/monitor/instances/:id/retry

- 简介：重试异常节点
- 权限：登录 + API 授权；申请须在数据范围内

重新执行出错的 HTTP 或脚本节点，申请恢复为「审批中」。HTTP 节点在后台执行，再次失败时申请重新变为「异常」。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 申请ID | > 0 |

#### 请求示例

```http
POST /api/v1/workflow/monitor/instances/15/retry
Authorization: Bearer <token>
```

#### 响应

```json
{"code": 200, "msg": "已重新执行", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 只有异常的流程可以重试 | 状态不是 `error` |
| 404 | 记录不存在: 申请不存在或不在您的数据范围内 | ID 不存在或超出数据范围 |
