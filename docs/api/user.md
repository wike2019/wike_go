# 用户管理

路径前缀 `/api/v1/users`，代码见 `server/controller/user.go`（数据权限见 `server/controller/datascope.go`，超级管理员保护见 `server/controller/auth.go` 的 `guardAdmin`），前端调用见 `web/src/api/user.ts`，类型见 `web/src/types/user.ts`。

用户对象字段（列表返回，不含密码）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 用户ID |
| username | string | 用户名，唯一 |
| nickname | string | 昵称 |
| phone | string | 手机号 |
| email | string | 邮箱，用于新登录地点的验证码 |
| avatar | string | 头像地址 |
| enabled | boolean | 是否启用，禁用后不能登录，已有会话立即失效 |
| isAdmin | boolean | 是否超级管理员，只由初始化创建，接口不能设置 |
| roleIds | integer[] | 所属角色ID，按 ID 升序，没有时为 `[]` |
| deptIds | integer[] | 所属部门ID，按 ID 升序，没有时为 `[]` |

## 普通账号的限制

超级管理员不受以下限制。普通账号在已获 API 授权的前提下：

- **数据范围**：列表只返回角色[数据权限](./role.md#数据权限)内的用户（本人始终可见）；按 ID 操作时，范围外的用户视为不存在，返回 `记录不存在: 用户不存在`。
- **不能修改超级管理员账号**：对范围内的超级管理员执行编辑、删除、启用或禁用、重置密码，返回 HTTP 403 `{"code": 403, "msg": "仅超级管理员可修改管理员账号", "trace_id": ""}`。
- **不能变更角色和部门**：`PUT /api/v1/users/:id/roles`、`PUT /api/v1/users/:id/depts` 仅超级管理员可调用；新增、编辑用户时 `roleIds`、`deptIds` 必须与用户当前的完全一致（新增时须为空），否则返回 HTTP 403 `{"code": 403, "msg": "仅超级管理员可分配角色和部门", "trace_id": ""}`。

## 密码规则

新增用户和重置密码按系统配置中的密码复杂度校验（见[系统配置](./setting.md)），默认至少 8 位；任何配置下最长 32 个字符。可选要求包含大写字母、小写字母、数字、特殊字符（字母、数字和空白以外的字符）。不满足时 `msg` 为策略描述，如 `参数错误: 密码需为8-32位`、`参数错误: 密码需为10-32位，且包含大写字母、数字`；超过 32 位时为 `参数错误: 密码不能超过32位`。

### GET /api/v1/users

- 简介：分页查询用户列表
- 权限：登录 + API 授权；受数据范围限制

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码，默认 1 | 见 [分页](./README.md#分页) |
| count | query | integer | 否 | 每页条数，默认 10 | 1–100 |
| username | query | string | 否 | 按用户名模糊搜索，首尾空格会被去掉 | |
| nickname | query | string | 否 | 按昵称模糊搜索，首尾空格会被去掉 | |
| phone | query | string | 否 | 按手机号模糊搜索，首尾空格会被去掉 | |
| email | query | string | 否 | 按邮箱模糊搜索，首尾空格会被去掉 | |
| orderKey | query | string | 否 | 排序字段，默认 `id` | `id`、`username`，其他值按 `id` |
| desc | query | boolean | 否 | 是否倒序，默认 `false` | `true`/`false`/`1`/`0` 等可解析为布尔的值 |

多个搜索条件同时生效（AND），排序相同时再按 `id` 升序。

#### 请求示例

```http
GET /api/v1/users?nickname=%E5%BC%A0&orderKey=username&desc=true&page=1&count=10
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 为用户对象数组：

```json
{
  "code": 200,
  "data": [
    {
      "id": 2,
      "username": "zhangsan",
      "nickname": "张三",
      "phone": "13800000000",
      "email": "zhangsan@example.com",
      "avatar": "",
      "enabled": true,
      "isAdmin": false,
      "roleIds": [1, 3],
      "deptIds": [2]
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `desc` 无法解析为布尔值 |
| 400 | 分页参数无效：page 必须大于0，count 必须为1-100 | HTTP 400，分页参数越界 |

### POST /api/v1/users

- 简介：新增用户
- 权限：登录 + API 授权；普通账号不能指定角色和部门

普通账号新增的用户不属于任何部门，若其数据权限不是「全部数据」，新增后在列表中看不到该用户。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| username | body | string | 是 | 用户名，首尾空格会被去掉 | 3–32 位字母、数字或下划线（`^[a-zA-Z0-9_]{3,32}$`）；唯一 |
| password | body | string | 是 | 初始密码 | 见 [密码规则](#密码规则) |
| nickname | body | string | 否 | 昵称，首尾空格会被去掉 | 最长 32 个字符 |
| phone | body | string | 否 | 手机号，首尾空格会被去掉 | 非空时为 1 开头的 11 位数字 |
| email | body | string | 否 | 邮箱，首尾空格会被去掉 | 非空时匹配 `^[^\s@]+@[^\s@]+\.[^\s@]+$` |
| avatar | body | string | 否 | 头像地址，首尾空格会被去掉 | 未校验 |
| enabled | body | boolean | 否 | 是否启用，**省略时为 `false`（禁用）** | |
| roleIds | body | integer[] | 否 | 角色ID，重复的会去重 | 每个角色都必须存在；普通账号只能为空 |
| deptIds | body | integer[] | 否 | 部门ID，重复的会去重 | 每个部门都必须存在；普通账号只能为空 |

#### 请求示例

```http
POST /api/v1/users
Authorization: Bearer <token>
Content-Type: application/json

{
  "username": "zhangsan",
  "password": "<初始密码>",
  "nickname": "张三",
  "phone": "13800000000",
  "email": "zhangsan@example.com",
  "avatar": "",
  "enabled": true,
  "roleIds": [1],
  "deptIds": [2]
}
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
| 400 | 参数错误: 用户名需为3-32位字母、数字或下划线 | `username` 格式不符 |
| 400 | 参数错误: 昵称不能超过32个字符 | `nickname` 超过 32 个字符 |
| 400 | 参数错误: 手机号格式错误 | `phone` 格式不符 |
| 400 | 参数错误: 邮箱格式错误 | `email` 格式不符 |
| 400 | 参数错误: 用户名「zhangsan」已存在 | `username` 与其他用户重复 |
| 400 | 参数错误: 部分角色不存在 | `roleIds` 中有不存在的角色 |
| 400 | 参数错误: 部分部门不存在 | `deptIds` 中有不存在的部门 |
| 403 | 仅超级管理员可分配角色和部门 | HTTP 403，普通账号传了非空的 `roleIds` 或 `deptIds` |
| 400 | 参数错误: 密码需为8-32位 | 密码不满足复杂度要求，`msg` 随策略变化，见 [密码规则](#密码规则) |
| 400 | 参数错误: 密码不能超过32位 | 密码超过 32 个字符 |

### PUT /api/v1/users/:id

- 简介：编辑用户
- 权限：登录 + API 授权；受数据范围限制；普通账号不能修改超级管理员账号，也不能变更角色和部门

整体覆盖用户的基本信息：`username`、`nickname`、`phone`、`email`、`avatar`、`enabled` 未传时按空值保存（`enabled` 省略即禁用）。不修改密码，改密码请用 [`PUT /api/v1/users/:id/password`](#put-apiv1usersidpassword)。

- 超级管理员调用时，同时按 `roleIds`、`deptIds` 整体覆盖用户的角色和部门，**省略即清空**。
- 普通账号调用时，`roleIds`、`deptIds` 必须与用户当前的完全一致（顺序、重复不影响），角色和部门不会被改动。
- `enabled` 为 `false` 时，用户已有的会话立即失效；超级管理员账号不能被禁用。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0；在数据范围内 |
| username | body | string | 是 | 用户名，首尾空格会被去掉 | 3–32 位字母、数字或下划线；除自身外唯一 |
| nickname | body | string | 否 | 昵称，首尾空格会被去掉 | 最长 32 个字符 |
| phone | body | string | 否 | 手机号，首尾空格会被去掉 | 非空时为 1 开头的 11 位数字 |
| email | body | string | 否 | 邮箱，首尾空格会被去掉 | 非空时匹配 `^[^\s@]+@[^\s@]+\.[^\s@]+$` |
| avatar | body | string | 否 | 头像地址，首尾空格会被去掉 | 未校验 |
| enabled | body | boolean | 否 | 是否启用，省略时为 `false` | 超级管理员账号必须为 `true` |
| roleIds | body | integer[] | 否 | 角色ID，重复的会去重 | 每个角色都必须存在；普通账号须与当前一致 |
| deptIds | body | integer[] | 否 | 部门ID，重复的会去重 | 每个部门都必须存在；普通账号须与当前一致 |

`password` 字段会被忽略。

#### 请求示例

```http
PUT /api/v1/users/2
Authorization: Bearer <token>
Content-Type: application/json

{
  "username": "zhangsan",
  "nickname": "张三丰",
  "phone": "13800000000",
  "email": "zhangsan@example.com",
  "avatar": "",
  "enabled": true,
  "roleIds": [1, 3],
  "deptIds": [2]
}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在或不在数据范围内 |
| 403 | 仅超级管理员可修改管理员账号 | HTTP 403，普通账号编辑超级管理员 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 用户名需为3-32位字母、数字或下划线 | `username` 格式不符 |
| 400 | 参数错误: 昵称不能超过32个字符 | `nickname` 超过 32 个字符 |
| 400 | 参数错误: 手机号格式错误 | `phone` 格式不符 |
| 400 | 参数错误: 邮箱格式错误 | `email` 格式不符 |
| 400 | 参数错误: 用户名「lisi」已存在 | `username` 与其他用户重复 |
| 400 | 参数错误: 部分角色不存在 | `roleIds` 中有不存在的角色 |
| 400 | 参数错误: 部分部门不存在 | `deptIds` 中有不存在的部门 |
| 403 | 仅超级管理员可分配角色和部门 | HTTP 403，普通账号提交的 `roleIds` 或 `deptIds` 与当前不一致 |
| 400 | 参数错误: 超级管理员不能禁用 | 超级管理员编辑超级管理员账号且 `enabled` 为 `false` |

### DELETE /api/v1/users/:id

- 简介：删除用户
- 权限：登录 + API 授权；受数据范围限制；不能删除超级管理员账号

删除用户及其角色、部门关联。被删除用户的 Token 在下次请求时返回 401。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0；在数据范围内；不能是超级管理员 |

#### 请求示例

```http
DELETE /api/v1/users/3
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
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在或不在数据范围内 |
| 403 | 仅超级管理员可修改管理员账号 | HTTP 403，普通账号删除超级管理员 |
| 400 | 参数错误: 超级管理员不能删除 | 超级管理员删除超级管理员账号 |

### PUT /api/v1/users/:id/roles

- 简介：设置用户角色
- 权限：仅超级管理员

整体覆盖用户的角色，立即影响其 API 授权和数据范围。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0 |
| roleIds | body | integer[] | 否 | 角色ID，重复的会去重；省略、`null` 或 `[]` 表示清空 | 每个角色都必须存在 |

#### 请求示例

```http
PUT /api/v1/users/2/roles
Authorization: Bearer <token>
Content-Type: application/json

{"roleIds": [1, 3]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "角色已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分角色不存在 | `roleIds` 中有不存在的角色 |

### PUT /api/v1/users/:id/depts

- 简介：设置用户所属部门
- 权限：仅超级管理员

整体覆盖用户所属的部门，立即影响数据范围的判定。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0 |
| deptIds | body | integer[] | 否 | 部门ID，重复的会去重；省略、`null` 或 `[]` 表示清空 | 每个部门都必须存在 |

#### 请求示例

```http
PUT /api/v1/users/2/depts
Authorization: Bearer <token>
Content-Type: application/json

{"deptIds": [2]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "部门已保存", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分部门不存在 | `deptIds` 中有不存在的部门 |

### PUT /api/v1/users/:id/enabled

- 简介：启用或禁用用户
- 权限：登录 + API 授权；受数据范围限制；普通账号不能修改超级管理员账号，超级管理员账号不能被禁用

禁用后用户已有的会话立即失效（再次请求返回 401），启用不影响会话。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0；在数据范围内 |
| enabled | body | boolean | 是 | `true` 启用，`false` 禁用 | 不能省略或为 `null` |

#### 请求示例

```http
PUT /api/v1/users/3/enabled
Authorization: Bearer <token>
Content-Type: application/json

{"enabled": false}
```

#### 响应

操作提示，`msg` 为「已启用」或「已禁用」：

```json
{"code": 200, "msg": "已禁用", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在或不在数据范围内 |
| 403 | 仅超级管理员可修改管理员账号 | HTTP 403，普通账号操作超级管理员 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或 `enabled` 缺失、为 `null`、不是布尔值 |
| 400 | 参数错误: 超级管理员不能禁用 | 超级管理员禁用超级管理员账号 |

### PUT /api/v1/users/:id/password

- 简介：重置用户密码
- 权限：登录 + API 授权；受数据范围限制；普通账号不能修改超级管理员账号

直接设置新密码，无需旧密码。重置后该用户已有的会话立即失效，需用新密码重新登录。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 用户ID | > 0；在数据范围内 |
| password | body | string | 是 | 新密码 | 见 [密码规则](#密码规则) |

#### 请求示例

```http
PUT /api/v1/users/2/password
Authorization: Bearer <token>
Content-Type: application/json

{"password": "<新密码>"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "密码已重置", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 用户ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 用户不存在 | 用户不存在或不在数据范围内 |
| 403 | 仅超级管理员可修改管理员账号 | HTTP 403，普通账号重置超级管理员的密码 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 密码需为8-32位 | 密码为空或不满足复杂度要求，`msg` 随策略变化，见 [密码规则](#密码规则) |
| 400 | 参数错误: 密码不能超过32位 | 密码超过 32 个字符 |
