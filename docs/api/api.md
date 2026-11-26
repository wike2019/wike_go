# API管理

路径前缀 `/api/v1/apis`，代码见 `server/controller/api.go`，前端调用见 `web/src/api/sysApi.ts`，类型见 `web/src/types/api.ts`。

API 记录（表 `sys_apis`）由内核在启动时根据 `kernel.Router` 注册的路由自动同步（`core/kernel/api.go` 的 `SyncApis`）：新路由自动新增，分组和简介随代码更新，已删除的路由连同角色对它的授权一起删除。因此这里没有新增、编辑、删除接口，只负责查询和把 API 授予角色。普通账号访问接口时按 **方法 + 路由模板** 匹配这些记录，见 [README 授权](./README.md#授权)。

API 对象字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | API ID |
| path | string | 完整路由模板，如 `/api/v1/users/:id/password` |
| method | string | HTTP 方法，大写，如 `PUT` |
| group | string | 所属分组，即控制器的 `GroupName()`，如 `用户管理` |
| description | string | 简介，即注册路由时填写的简介 |

`(path, method)` 唯一。

### GET /api/v1/apis

- 简介：分页查询API列表
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码，默认 1 | 见 [分页](./README.md#分页) |
| count | query | integer | 否 | 每页条数，默认 10 | 1–100 |
| path | query | string | 否 | 按路径模糊搜索 | 不去除首尾空格 |
| description | query | string | 否 | 按简介模糊搜索 | 不去除首尾空格 |
| group | query | string | 否 | 按分组精确筛选 | |
| method | query | string | 否 | 按方法精确筛选 | 区分大小写，应传大写 |
| orderKey | query | string | 否 | 排序字段，默认 `id` | `id`、`path`、`group`、`method`，其他值按 `id` |
| desc | query | boolean | 否 | 是否倒序，默认 `false` | `true`/`false`/`1`/`0` 等可解析为布尔的值 |

排序相同时再按 `id` 升序。

#### 请求示例

```http
GET /api/v1/apis?group=%E7%94%A8%E6%88%B7%E7%AE%A1%E7%90%86&method=PUT&orderKey=path&page=1&count=10
Authorization: Bearer <token>
```

#### 响应

分页列表，`data` 为 API 对象数组：

```json
{
  "code": 200,
  "data": [
    {"id": 31, "path": "/api/v1/users/:id", "method": "PUT", "group": "用户管理", "description": "编辑用户"},
    {"id": 35, "path": "/api/v1/users/:id/password", "method": "PUT", "group": "用户管理", "description": "重置用户密码"}
  ],
  "page": {"sumPage": 1, "sumCount": 2, "page": 1, "count": 10},
  "traceId": ""
}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `desc` 无法解析为布尔值 |
| 400 | 分页参数无效：page 必须大于0，count 必须为1-100 | HTTP 400，分页参数越界 |

### GET /api/v1/apis/all

- 简介：获取全部API
- 权限：登录 + API 授权

返回全部 API，不分页，按分组、路径、方法升序，供角色授权页面构建勾选树。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/apis/all
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为 API 对象数组：

```json
[
  {"id": 12, "path": "/api/v1/apis", "method": "GET", "group": "API管理", "description": "分页查询API列表"},
  {"id": 13, "path": "/api/v1/apis/:id/roles", "method": "GET", "group": "API管理", "description": "获取API已分配的角色"}
]
```

### GET /api/v1/apis/groups

- 简介：获取API分组列表
- 权限：登录 + API 授权

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/apis/groups
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为去重后按名称升序的分组名数组，没有时为 `[]`：

```json
["API管理", "登录认证", "用户管理", "角色管理"]
```

### GET /api/v1/apis/:id/roles

- 简介：获取API已分配的角色
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | API ID | > 0 |

#### 请求示例

```http
GET /api/v1/apis/35/roles
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为被授予该 API 的角色ID数组，按 ID 升序，没有时为 `[]`：

```json
[1, 2]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: APIID无效 | `id` 不是正整数 |
| 404 | 记录不存在: API不存在 | API 不存在 |

### PUT /api/v1/apis/:id/roles

- 简介：设置可访问API的角色
- 权限：仅超级管理员

整体覆盖被授予该 API 的角色，立即生效。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | API ID | > 0 |
| roleIds | body | integer[] | 否 | 角色ID列表，重复的会去重；省略、`null` 或 `[]` 表示取消全部角色的授权 | 每个角色都必须存在 |

#### 请求示例

```http
PUT /api/v1/apis/35/roles
Authorization: Bearer <token>
Content-Type: application/json

{"roleIds": [1, 2]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "分配成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: APIID无效 | `id` 不是正整数 |
| 404 | 记录不存在: API不存在 | API 不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分角色不存在 | `roleIds` 中有不存在的角色 |
