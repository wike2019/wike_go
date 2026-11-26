# 角色管理

路径前缀 `/api/v1/roles`，代码见 `server/controller/role.go`（数据权限的合并与过滤见 `server/controller/datascope.go`），前端调用见 `web/src/api/role.ts`，类型见 `web/src/types/role.ts`。

角色承载三类授权：菜单和按钮权限（前端展示）、API 权限（后端接口访问，见 [README 授权](./README.md#授权)）、数据权限（列表可见范围）。一个用户可拥有多个角色，权限取并集。全部写接口仅超级管理员可调用，授权变更立即生效。

角色对象字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 角色ID |
| name | string | 角色名称，唯一 |
| remark | string | 备注 |
| dataScope | integer | 数据权限范围，取值见下表 |

## 数据权限

| dataScope | 含义 | 可见数据 |
| --- | --- | --- |
| 1 | 全部数据 | 不过滤 |
| 2 | 本部门 | 用户所属部门的数据 |
| 3 | 本部门及以下 | 用户所属部门及其全部子孙部门的数据 |
| 4 | 仅本人 | 只有本人的数据；新建角色的默认值 |
| 5 | 自定义部门 | 角色指定部门（`deptIds`）的数据 |

合并规则（`loadDataScope`）：

- 超级管理员不受数据权限限制。
- 用户任一角色为「全部数据」即不过滤；否则可见各角色部门集合的并集，**本人的数据始终可见**。
- 没有角色、或部门集合为空（如「本部门」但用户不属于任何部门）时，只能看到本人的数据。
- 「属于某部门」的判定：用户按 `user_depts` 关联；字典按创建人所在部门归属。当前应用于 [用户管理](./user.md) 和字典管理。

### GET /api/v1/roles

- 简介：获取角色列表
- 权限：登录 + API 授权

返回全部角色，不分页，按 ID 升序。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/roles
Authorization: Bearer <token>
```

#### 响应

直接返回数据，没有角色时为 `[]`：

```json
[
  {"id": 1, "name": "运营", "remark": "运营人员", "dataScope": 3},
  {"id": 2, "name": "审计", "remark": "", "dataScope": 4}
]
```

### POST /api/v1/roles

- 简介：新增角色
- 权限：仅超级管理员

新角色的数据权限固定为「仅本人」（4），请求体中的 `id`、`dataScope` 会被忽略；数据权限通过 [`PUT /api/v1/roles/:id/data-scope`](#put-apiv1rolesiddata-scope) 设置。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 角色名称，首尾空格会被去掉 | 最长 32 个字符；唯一 |
| remark | body | string | 否 | 备注 | 未限制长度 |

#### 请求示例

```http
POST /api/v1/roles
Authorization: Bearer <token>
Content-Type: application/json

{"name": "运营", "remark": "运营人员"}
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
| 400 | 参数错误: 角色名称不能为空 | `name` 为空或只有空格 |
| 400 | 参数错误: 角色名称不能超过32个字符 | `name` 超过 32 个字符 |
| 400 | 参数错误: 角色「运营」已存在 | `name` 与其他角色重复 |

### PUT /api/v1/roles/:id

- 简介：编辑角色
- 权限：仅超级管理员

只更新 `name` 和 `remark`，`remark` 未传时被清空；数据权限不受影响。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |
| name | body | string | 是 | 角色名称，首尾空格会被去掉 | 最长 32 个字符；除自身外唯一 |
| remark | body | string | 否 | 备注 | 未限制长度 |

#### 请求示例

```http
PUT /api/v1/roles/1
Authorization: Bearer <token>
Content-Type: application/json

{"name": "运营主管", "remark": "负责运营审核"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 角色名称不能为空 | `name` 为空或只有空格 |
| 400 | 参数错误: 角色名称不能超过32个字符 | `name` 超过 32 个字符 |
| 400 | 参数错误: 角色「审计」已存在 | `name` 与其他角色重复 |

### DELETE /api/v1/roles/:id

- 简介：删除角色
- 权限：仅超级管理员

删除角色，并在同一事务中清除它的菜单、按钮、API、自定义部门授权，以及用户与该角色的关联。已分配给用户的角色也可以直接删除。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/roles/2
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
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |

### GET /api/v1/roles/:id/permissions

- 简介：获取角色的菜单和按钮权限
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |

#### 请求示例

```http
GET /api/v1/roles/1/permissions
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{"menuIds": [1, 2, 3], "buttons": {"2": ["add", "edit"]}}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| menuIds | integer[] | 已授予的菜单ID，按 ID 升序，包含自动补齐的祖先菜单；没有时为 `[]` |
| buttons | object | 键为菜单ID（字符串），值为该菜单下已授予的按钮名，按名称升序；没有时为 `{}` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |

### PUT /api/v1/roles/:id/permissions

- 简介：保存角色的菜单和按钮权限
- 权限：仅超级管理员

整体覆盖角色的菜单和按钮权限，勾选的菜单会自动补齐全部祖先菜单。可选的 `apiIds` 与菜单、按钮在同一事务中保存：传 `[]` 清空 API 权限，省略该字段则不改动 API 权限（兼容旧版仅保存菜单的调用）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |
| menuIds | body | integer[] | 否 | 授予的菜单ID；省略或 `[]` 表示清空菜单权限 | 每个菜单都必须存在 |
| buttons | body | object | 否 | 键为菜单ID（字符串），值为按钮名数组；值为空数组的项被忽略，重复的按钮名会去重 | 键必须是存在的菜单，且在 `menuIds` 或其祖先中；按钮名必须是该菜单 `buttons[].name` 之一 |
| apiIds | body | integer[] | 否 | API ID 列表，重复的会去重；省略则保持原 API 权限 | 每个 API 都必须存在 |

#### 请求示例

```http
PUT /api/v1/roles/1/permissions
Authorization: Bearer <token>
Content-Type: application/json

{"menuIds": [3], "buttons": {"2": ["add", "edit"]}, "apiIds": [5, 6, 9]}
```

上例中菜单 3 的祖先 1、2 会被自动授予，因此可以分配菜单 2 的按钮。

#### 响应

操作提示：

```json
{"code": 200, "msg": "权限已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，字段类型不符，或 `buttons` 的键不是整数 |
| 400 | 参数错误: 部分API不存在 | `apiIds` 中有不存在的 API |
| 400 | 参数错误: 菜单ID 99 不存在 | `menuIds` 或 `buttons` 的键中有不存在的菜单 |
| 400 | 参数错误: 请先勾选菜单「菜单管理」再分配它的按钮 | `buttons` 中的菜单未被授予 |
| 400 | 参数错误: 菜单「菜单管理」没有按钮「export」 | 按钮名不属于该菜单 |

### GET /api/v1/roles/:id/apis

- 简介：获取角色的API权限
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |

#### 请求示例

```http
GET /api/v1/roles/1/apis
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为已授予的 API ID 数组（对应 [API管理](./api.md) 中的记录），按 ID 升序，没有时为 `[]`：

```json
[2, 3, 7]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |

### PUT /api/v1/roles/:id/apis

- 简介：保存角色的API权限
- 权限：仅超级管理员

整体覆盖角色可访问的 API，立即生效。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |
| apiIds | body | integer[] | 否 | API ID 列表，重复的会去重；省略、`null` 或 `[]` 表示清空 | 每个 API 都必须存在 |

#### 请求示例

```http
PUT /api/v1/roles/1/apis
Authorization: Bearer <token>
Content-Type: application/json

{"apiIds": [2, 3, 7]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "API权限已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分API不存在 | `apiIds` 中有不存在的 API |

### GET /api/v1/roles/:id/data-scope

- 简介：获取角色的数据权限
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |

#### 请求示例

```http
GET /api/v1/roles/1/data-scope
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{"dataScope": 5, "deptIds": [2, 4]}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| dataScope | integer | 数据权限范围，取值见 [数据权限](#数据权限) |
| deptIds | integer[] | 自定义部门ID，按 ID 升序；非自定义部门时为 `[]` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |

### PUT /api/v1/roles/:id/data-scope

- 简介：保存角色的数据权限
- 权限：仅超级管理员

整体覆盖角色的数据权限。`dataScope` 不是自定义部门（5）时忽略 `deptIds`，并清空已选的自定义部门。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 角色ID | > 0 |
| dataScope | body | integer | 是 | 数据权限范围 | 1–5，取值见 [数据权限](#数据权限) |
| deptIds | body | integer[] | 否 | 自定义部门ID，重复的会去重 | `dataScope` 为 5 时至少一个，且每个部门都必须存在 |

#### 请求示例

```http
PUT /api/v1/roles/1/data-scope
Authorization: Bearer <token>
Content-Type: application/json

{"dataScope": 5, "deptIds": [2, 4]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "数据权限已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 角色ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 角色不存在 | 角色不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 数据权限范围无效 | `dataScope` 缺失或不在 1–5 之间 |
| 400 | 参数错误: 自定义部门时请至少选择一个部门 | `dataScope` 为 5 但 `deptIds` 为空 |
| 400 | 参数错误: 部分部门不存在 | `deptIds` 中有不存在的部门 |
