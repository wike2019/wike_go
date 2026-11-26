# 菜单管理

路径前缀 `/api/v1/menus`，代码见 `server/controller/menu.go`（菜单祖先、子树计算和授予、回收见 `server/controller/permission.go`），前端调用见 `web/src/api/menu.ts`，类型见 `web/src/types/menu.ts`。

菜单是前端路由与侧边栏的数据来源，按 `parentId` 组成树，`parentId` 为 0 表示顶级菜单。每个菜单可定义若干按钮（`buttons`），角色通过 [角色管理](./role.md) 被授予菜单和按钮。除 `GET /api/v1/menus/tree` 外，写接口仅超级管理员可调用。

菜单对象字段（新增、编辑的请求体与菜单树中的节点相同）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 菜单ID |
| parentId | integer | 父菜单ID，0 为顶级 |
| name | string | 前端路由 Name，全局唯一 |
| path | string | 前端路由 Path |
| component | string | 前端组件文件路径，如 `views/system/menu/index.vue` |
| hidden | boolean | 是否在侧边栏隐藏 |
| sort | integer | 排序，同级按 `sort`、`id` 升序 |
| meta.title | string | 展示名称 |
| meta.icon | string | 图标名 |
| buttons | object[] | 菜单下的按钮，总是数组 |
| buttons[].name | string | 按钮标识，如 `add`，角色按此名称授权 |
| buttons[].desc | string | 按钮说明 |
| children | object[] | 子菜单，仅菜单树返回；没有子菜单时不返回该字段 |

### GET /api/v1/menus/tree

- 简介：获取菜单树
- 权限：登录

返回全部菜单组成的树，不按当前用户的角色过滤；前端根据 [`GET /api/v1/auth/profile`](./auth.md) 返回的 `permission.menuIds` 自行裁剪。同级按 `sort`、`id` 升序。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/menus/tree
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为顶级菜单数组，没有菜单时为 `[]`：

```json
[
  {
    "id": 1,
    "parentId": 0,
    "name": "system",
    "path": "/system",
    "component": "layout/index.vue",
    "hidden": false,
    "sort": 1,
    "meta": {"title": "系统管理", "icon": "setting"},
    "buttons": [],
    "children": [
      {
        "id": 2,
        "parentId": 1,
        "name": "menu",
        "path": "menu",
        "component": "views/system/menu/index.vue",
        "hidden": false,
        "sort": 1,
        "meta": {"title": "菜单管理", "icon": "menu"},
        "buttons": [{"name": "add", "desc": "新增"}, {"name": "edit", "desc": "编辑"}]
      }
    ]
  }
]
```

### POST /api/v1/menus

- 简介：新增菜单
- 权限：仅超级管理员

请求体中的 `id`、`children` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| parentId | body | integer | 否 | 父菜单ID，默认 0（顶级） | 非 0 时父菜单必须存在 |
| name | body | string | 是 | 路由 Name | 以英文字母开头，仅含字母、数字、下划线和中划线（`^[a-zA-Z][\w-]*$`）；全局唯一 |
| path | body | string | 是 | 路由 Path | 非空 |
| component | body | string | 是 | 组件文件路径 | 非空 |
| hidden | body | boolean | 否 | 是否隐藏，默认 `false` | |
| sort | body | integer | 否 | 排序，默认 0 | |
| meta.title | body | string | 是 | 展示名称 | 非空 |
| meta.icon | body | string | 否 | 图标名 | |
| buttons | body | object[] | 否 | 按钮列表，省略或 `null` 视为 `[]` | |
| buttons[].name | body | string | 否 | 按钮标识 | 未校验非空和重复 |
| buttons[].desc | body | string | 否 | 按钮说明 | |

#### 请求示例

```http
POST /api/v1/menus
Authorization: Bearer <token>
Content-Type: application/json

{
  "parentId": 1,
  "name": "menu",
  "path": "menu",
  "component": "views/system/menu/index.vue",
  "hidden": false,
  "sort": 1,
  "meta": {"title": "菜单管理", "icon": "menu"},
  "buttons": [{"name": "add", "desc": "新增"}, {"name": "edit", "desc": "编辑"}]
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
| 400 | 参数错误: 展示名称不能为空 | `meta.title` 为空 |
| 400 | 参数错误: 路由Name不能为空 | `name` 为空 |
| 400 | 参数错误: 路由Name需以英文字母开头，仅包含字母、数字、下划线和中划线 | `name` 格式不符 |
| 400 | 参数错误: 路由Path不能为空 | `path` 为空 |
| 400 | 参数错误: 文件路径不能为空 | `component` 为空 |
| 400 | 参数错误: 路由Name「menu」已存在 | `name` 与其他菜单重复 |
| 400 | 参数错误: 父菜单不存在 | `parentId` 或其祖先不存在 |

### PUT /api/v1/menus/:id

- 简介：编辑菜单
- 权限：仅超级管理员

整体覆盖菜单的全部字段，未传的字段按零值保存。保存后：

- 从 `buttons` 中移除的按钮，同时从所有角色的按钮权限中回收；
- 如果父节点变了，已拥有该菜单的角色会自动补齐新的祖先菜单（原祖先菜单的授权保留）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 菜单ID | > 0 |
| parentId | body | integer | 否 | 父菜单ID，0 为顶级 | 父菜单必须存在；不能是自己或自己的子孙菜单 |
| name | body | string | 是 | 路由 Name | 同新增；除自身外唯一 |
| path | body | string | 是 | 路由 Path | 非空 |
| component | body | string | 是 | 组件文件路径 | 非空 |
| hidden | body | boolean | 否 | 是否隐藏 | |
| sort | body | integer | 否 | 排序 | |
| meta.title | body | string | 是 | 展示名称 | 非空 |
| meta.icon | body | string | 否 | 图标名 | |
| buttons | body | object[] | 否 | 按钮列表，省略或 `null` 视为 `[]`（即删除全部按钮） | |
| buttons[].name | body | string | 否 | 按钮标识 | 未校验非空和重复 |
| buttons[].desc | body | string | 否 | 按钮说明 | |

#### 请求示例

```http
PUT /api/v1/menus/2
Authorization: Bearer <token>
Content-Type: application/json

{
  "parentId": 1,
  "name": "menu",
  "path": "menu",
  "component": "views/system/menu/index.vue",
  "hidden": false,
  "sort": 2,
  "meta": {"title": "菜单管理", "icon": "menu"},
  "buttons": [{"name": "edit", "desc": "编辑"}]
}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

先校验 ID 和请求体格式，再检查菜单是否存在，最后校验字段。

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 菜单ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 404 | 记录不存在: 菜单不存在 | 菜单不存在 |
| 400 | 参数错误: 展示名称不能为空 | `meta.title` 为空 |
| 400 | 参数错误: 路由Name不能为空 | `name` 为空 |
| 400 | 参数错误: 路由Name需以英文字母开头，仅包含字母、数字、下划线和中划线 | `name` 格式不符 |
| 400 | 参数错误: 路由Path不能为空 | `path` 为空 |
| 400 | 参数错误: 文件路径不能为空 | `component` 为空 |
| 400 | 参数错误: 路由Name「dashboard」已存在 | `name` 与其他菜单重复 |
| 400 | 参数错误: 不能把自己或自己的子菜单设为父节点 | `parentId` 为自身或子孙菜单 |
| 400 | 参数错误: 父菜单不存在 | `parentId` 或其祖先不存在 |

### DELETE /api/v1/menus/:id

- 简介：删除菜单
- 权限：仅超级管理员

只能删除没有子菜单的菜单。删除时一并回收所有角色对该菜单及其按钮的授权。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 菜单ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/menus/3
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
| 400 | 参数错误: 菜单ID无效 | `id` 不是正整数 |
| 400 | 参数错误: 请先删除子菜单 | 该菜单下还有子菜单 |
| 404 | 记录不存在: 菜单不存在 | 菜单不存在 |

### GET /api/v1/menus/:id/roles

- 简介：获取菜单已分配的角色
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 菜单ID | > 0 |

#### 请求示例

```http
GET /api/v1/menus/2/roles
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为可访问该菜单的角色ID数组，按 ID 升序，没有时为 `[]`：

```json
[1, 2]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 菜单ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 菜单不存在 | 菜单不存在 |

### PUT /api/v1/menus/:id/roles

- 简介：设置可访问菜单的角色
- 权限：仅超级管理员

整体覆盖可访问该菜单的角色，与当前分配比较后：

- 新增的角色获得该菜单及其全部祖先菜单；
- 移除的角色失去该菜单及其全部子孙菜单，以及这些菜单下的按钮权限。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 菜单ID | > 0 |
| roleIds | body | integer[] | 否 | 角色ID列表，重复的会去重；省略、`null` 或 `[]` 表示移除全部角色 | 每个角色都必须存在 |

#### 请求示例

```http
PUT /api/v1/menus/2/roles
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
| 400 | 参数错误: 菜单ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 菜单不存在 | 菜单不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON 或字段类型不符 |
| 400 | 参数错误: 部分角色不存在 | `roleIds` 中有不存在的角色 |
