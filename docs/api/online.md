# 在线用户

路径前缀 `/api/v1/online-users`，代码见 `server/controller/online.go`（会话存储见 `server/auth/online.go`），前端调用见 `web/src/api/online.ts`，类型见 `web/src/types/online.ts`。

在线会话保存在 Redis 中：登录后第一次通过认证的请求登记会话（记录当时的 IP 和 User-Agent），之后每次请求刷新最后访问时间，会话随 Token 过期。每个账号同一时间只有一个会话。

数据范围：两个接口都按**用户**的数据范围过滤（与用户列表相同，用户通过所属部门归属），只能看到和强退范围内用户的会话。账号已删除、已禁用或重置过密码（会话版本不一致）的失效会话不显示也不能强退。

### GET /api/v1/online-users

- 简介：分页查询在线用户
- 权限：登录 + API 授权；受数据范围限制

按最后访问时间倒序（最近活跃在前）分页返回。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码 | 见 README「分页」 |
| count | query | integer | 否 | 每页条数 | 见 README「分页」 |
| ip | query | string | 否 | 按 IP 模糊搜索（子串匹配），首尾空格会被去掉 | |
| username | query | string | 否 | 按用户名模糊搜索（子串匹配，不区分大小写），首尾空格会被去掉 | |

#### 请求示例

```http
GET /api/v1/online-users?page=1&count=10&username=zhang
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "sessionId": "0b7c1f2e-5d4a-4c3b-9a8e-1f2d3c4b5a69",
      "userId": 2,
      "username": "zhangsan",
      "nickname": "张三",
      "deptNames": ["研发部"],
      "ip": "203.0.113.5",
      "location": "江苏省 南京市",
      "browser": "Chrome 139",
      "os": "Windows 10",
      "loginAt": "2026-09-28T09:00:00+08:00",
      "lastAccessAt": "2026-09-28T10:15:00+08:00",
      "current": false
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| sessionId | string | 会话ID，用于强制下线 |
| userId | integer | 用户ID |
| username | string | 用户名 |
| nickname | string | 昵称 |
| deptNames | string[] | 所属部门名称，按部门排序，没有时为 `[]` |
| ip | string | 会话登记时（登录后首次访问）的 IP |
| location | string | IP 归属地（ip2region），如「江苏省 南京市」，无法识别时为空 |
| browser | string | 浏览器名称和主版本号，由 User-Agent 解析 |
| os | string | 操作系统名称和版本，由 User-Agent 解析 |
| loginAt | string | 会话登记时间（登录后首次访问的时间） |
| lastAccessAt | string | 最后访问时间 |
| current | boolean | 是否为发起查询的会话本身；当前会话不能强退 |

#### 错误

无特有错误，分页参数错误见 README「分页」。

### DELETE /api/v1/online-users

- 简介：强制在线用户下线
- 权限：登录 + API 授权；受数据范围限制；仅超级管理员可强退超级管理员的会话

批量强退会话，请求体为 JSON（DELETE 带请求体）。被强退的会话立即失效，其 Token 再访问返回 401「登录已失效，请重新登录」。

- 请求中包含当前会话时整批拒绝。
- 不存在、已下线、失效或超出数据范围的会话 ID 会被静默跳过；只要有一个会话被强退就返回成功，`msg` 中为实际强退的数量。
- 普通账号的目标中包含超级管理员的会话时整批拒绝（HTTP 403），不会强退任何会话。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| sessionIds | body | string[] | 是 | 要强退的会话ID，取自列表的 `sessionId` | 1–100 个 |

#### 请求示例

```http
DELETE /api/v1/online-users
Authorization: Bearer <token>
Content-Type: application/json

{"sessionIds": ["0b7c1f2e-5d4a-4c3b-9a8e-1f2d3c4b5a69"]}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已强退1个会话", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 请选择1-100个会话 | `sessionIds` 为空、缺失或超过 100 个 |
| 400 | 参数错误: 不能强退当前会话，请使用退出登录 | `sessionIds` 包含当前会话 |
| 403 | 仅超级管理员可强退管理员会话 | HTTP 403；普通账号的目标中包含超级管理员的会话 |
| 404 | 记录不存在: 会话不存在或已下线 | 没有任何会话被强退（全部不存在、已下线或超出数据范围） |
