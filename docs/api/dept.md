# 部门管理

路径前缀 `/api/v1/depts`，代码见 `server/controller/dept.go`，前端调用见 `web/src/api/dept.ts`，类型见 `web/src/types/dept.ts`。

部门按 `parentId` 组成树，`parentId` 为 0 表示顶级部门。用户与部门是多对多关系（`user_depts`），角色的[数据权限](./role.md#数据权限)据此判断数据归属；部门负责人（`leaderId`）用于工作流的「部门负责人」审批人。全部写接口仅超级管理员可调用。部门接口不受数据权限限制。

部门对象字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 部门ID |
| parentId | integer | 上级部门ID，0 为顶级 |
| name | string | 部门名称，同一上级下唯一 |
| sort | integer | 排序，同级按 `sort`、`id` 升序 |
| leaderId | integer | 部门负责人的用户ID，0 表示未设置 |
| children | object[] | 下级部门，仅部门树返回；没有下级时不返回该字段 |

### GET /api/v1/depts/tree

- 简介：获取部门树
- 权限：登录 + API 授权

返回全部部门组成的树。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/depts/tree
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为顶级部门数组，没有部门时为 `[]`：

```json
[
  {
    "id": 1,
    "parentId": 0,
    "name": "总公司",
    "sort": 0,
    "leaderId": 2,
    "children": [
      {"id": 2, "parentId": 1, "name": "研发部", "sort": 1, "leaderId": 0},
      {"id": 3, "parentId": 1, "name": "市场部", "sort": 2, "leaderId": 5}
    ]
  }
]
```

### POST /api/v1/depts

- 简介：新增部门
- 权限：仅超级管理员

请求体中的 `id`、`children` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| parentId | body | integer | 否 | 上级部门ID，默认 0（顶级） | 非 0 时上级部门必须存在 |
| name | body | string | 是 | 部门名称，首尾空格会被去掉 | 最长 32 个字符；同一上级下唯一 |
| sort | body | integer | 否 | 排序，默认 0 | |
| leaderId | body | integer | 否 | 部门负责人用户ID，默认 0（未设置） | 非 0 时用户必须存在 |

#### 请求示例

```http
POST /api/v1/depts
Authorization: Bearer <token>
Content-Type: application/json

{"parentId": 1, "name": "研发部", "sort": 1, "leaderId": 2}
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
| 400 | 参数错误: 部门名称不能为空 | `name` 为空或只有空格 |
| 400 | 参数错误: 部门名称不能超过32个字符 | `name` 超过 32 个字符 |
| 400 | 参数错误: 部门负责人不存在 | `leaderId` 对应的用户不存在 |
| 400 | 参数错误: 上级部门不存在 | `parentId` 或其祖先不存在 |
| 400 | 参数错误: 同级部门「研发部」已存在 | 同一上级下已有同名部门 |

### PUT /api/v1/depts/:id

- 简介：编辑部门
- 权限：仅超级管理员

整体覆盖部门的全部字段，未传的字段按零值保存（例如省略 `leaderId` 会清除负责人）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 部门ID | > 0 |
| parentId | body | integer | 否 | 上级部门ID，0 为顶级 | 上级部门必须存在；不能是自己或自己的下级部门 |
| name | body | string | 是 | 部门名称，首尾空格会被去掉 | 最长 32 个字符；同一上级下除自身外唯一 |
| sort | body | integer | 否 | 排序 | |
| leaderId | body | integer | 否 | 部门负责人用户ID，0 表示未设置 | 非 0 时用户必须存在 |

#### 请求示例

```http
PUT /api/v1/depts/2
Authorization: Bearer <token>
Content-Type: application/json

{"parentId": 1, "name": "研发中心", "sort": 1, "leaderId": 2}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 部门ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 部门不存在 | 部门不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部门名称不能为空 | `name` 为空或只有空格 |
| 400 | 参数错误: 部门名称不能超过32个字符 | `name` 超过 32 个字符 |
| 400 | 参数错误: 部门负责人不存在 | `leaderId` 对应的用户不存在 |
| 400 | 参数错误: 不能把自己或自己的子部门设为上级部门 | `parentId` 为自身或下级部门 |
| 400 | 参数错误: 上级部门不存在 | `parentId` 或其祖先不存在 |
| 400 | 参数错误: 同级部门「研发中心」已存在 | 同一上级下已有同名部门 |

### DELETE /api/v1/depts/:id

- 简介：删除部门
- 权限：仅超级管理员

只能删除没有下级部门的部门。删除时一并移除该部门的成员关联，以及角色「自定义部门」数据权限中的该部门；成员账号本身不受影响。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 部门ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/depts/2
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
| 400 | 参数错误: 部门ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 部门不存在 | 部门不存在 |
| 400 | 参数错误: 请先删除子部门 | 该部门下还有下级部门 |

### GET /api/v1/depts/:id/users

- 简介：获取部门成员
- 权限：登录 + API 授权

只返回直接属于该部门的成员，不含下级部门的成员。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 部门ID | > 0 |

#### 请求示例

```http
GET /api/v1/depts/1/users
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为成员的用户ID数组，按 ID 升序，没有时为 `[]`：

```json
[1, 3]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 部门ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 部门不存在 | 部门不存在 |

### PUT /api/v1/depts/:id/users

- 简介：保存部门成员
- 权限：仅超级管理员

整体覆盖该部门的成员；不影响这些用户在其他部门的归属。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 部门ID | > 0 |
| userIds | body | integer[] | 否 | 成员用户ID，重复的会去重；省略、`null` 或 `[]` 表示清空成员 | 每个用户都必须存在 |

#### 请求示例

```http
PUT /api/v1/depts/1/users
Authorization: Bearer <token>
Content-Type: application/json

{"userIds": [1, 3]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "成员已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 部门ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 部门不存在 | 部门不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分用户不存在 | `userIds` 中有不存在的用户 |
