# 登录认证

路径前缀 `/api/v1/auth`，代码见 `server/controller/auth.go`、`server/controller/loginVerify.go`，前端调用见 `web/src/api/auth.ts`。

登录限流：同一 IP 登录失败（用户名或密码错误、账号已禁用、验证码错误）连续 3 次，或 1 小时内累计 5 次，该 IP 被封禁 1 小时。封禁期间登录和验证码确认接口返回 HTTP 429，即使密码正确。

### POST /api/v1/auth/login

- 简介：账号密码登录
- 权限：公开

密码正确后分两种情况：

- 常用登录地点（该 IP 或同一归属地 90 天内登录成功过），或未配置发件邮箱、用户没有有效邮箱时，直接返回 `token`。
- 新登录地点且可发邮件时，不返回 `token`，而是向用户邮箱发送 6 位验证码并返回 `verify`，需再调用 [`POST /api/v1/auth/login/verify`](#post-apiv1authloginverify) 完成登录。

新登录会使该账号之前的 Token 失效。每次登录尝试都会写入登录日志。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| username | body | string | 是 | 用户名，首尾空格会被去掉 | 最长 32 字节 |
| password | body | string | 是 | 密码 | 最长 128 字节 |

#### 请求示例

```http
POST /api/v1/auth/login
Content-Type: application/json

{"username": "admin", "password": "<密码>"}
```

#### 响应

直接返回数据。常用地点登录成功：

```json
{"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.<payload>.<signature>"}
```

需要邮箱验证：

```json
{"verify": {"ticket": "3f6c1e0a-…", "email": "a***@example.com", "expiresIn": 600}}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| token | string | 登录 Token，后续请求放在 `Authorization: Bearer <token>` |
| verify.ticket | string | 验证凭据，只能由发起登录的 IP 使用 |
| verify.email | string | 脱敏后的收件邮箱 |
| verify.expiresIn | integer | 验证码有效期（秒），当前为 600 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON |
| 400 | 参数错误: 请输入用户名和密码 | 用户名或密码为空 |
| 400 | 参数错误: 用户名或密码错误 | 用户不存在、密码错误，或用户名、密码超长 |
| 400 | 参数错误: 账号已被禁用 | 账号已禁用 |
| 400 | 参数错误: 验证码发送过于频繁，请1分钟后重试 | 同一账号 1 分钟内已发送过验证码 |
| 400 | 参数错误: 新登录地点需要邮箱验证，但验证码发送失败，请稍后重试或联系管理员 | 验证码邮件发送失败 |
| 429 | 登录失败次数过多，该IP已被限制1小时 | HTTP 429，响应头 `Retry-After` 为剩余秒数 |

### POST /api/v1/auth/login/verify

- 简介：新登录地点邮箱验证码确认
- 权限：公开

凭 [`POST /api/v1/auth/login`](#post-apiv1authlogin) 返回的 `verify.ticket` 和邮件中的验证码完成登录。凭据只能由发起登录的 IP 使用，且必须是该账号最新的凭据；验证通过后立即作废，同一凭据最多尝试 5 次。验证码错误计入 IP 登录失败次数。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| ticket | body | string | 是 | 登录接口返回的 `verify.ticket` | 最长 128 字节 |
| code | body | string | 是 | 邮件中的 6 位验证码，首尾空格会被去掉 | 6 位 |

#### 请求示例

```http
POST /api/v1/auth/login/verify
Content-Type: application/json

{"ticket": "3f6c1e0a-…", "code": "482913"}
```

#### 响应

直接返回数据：

```json
{"token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.<payload>.<signature>"}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON |
| 400 | 参数错误: 验证码已失效，请重新登录 | `ticket` 为空、超长、已过期、已使用、被新验证码替代或换了 IP |
| 400 | 参数错误: 请输入6位验证码 | 验证码长度不是 6 |
| 400 | 参数错误: 验证码错误 | 验证码错误 |
| 400 | 参数错误: 验证码错误次数过多，请重新登录 | 第 5 次错误，凭据作废 |
| 400 | 参数错误: 账号状态已变化，请重新登录 | 验证期间账号被删除、禁用或重置密码 |
| 429 | 登录失败次数过多，该IP已被限制1小时 | HTTP 429，响应头 `Retry-After` 为剩余秒数 |

### POST /api/v1/auth/logout

- 简介：退出登录
- 权限：登录

使当前账号的会话失效。

#### 请求参数

无

#### 请求示例

```http
POST /api/v1/auth/logout
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "已退出登录", "traceId": ""}
```

### GET /api/v1/auth/profile

- 简介：获取当前登录用户及其权限
- 权限：登录

返回当前用户信息，以及其全部角色合并后的菜单和按钮权限。超级管理员拥有全部权限，`permission` 固定为空。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/auth/profile
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "user": {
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
  },
  "permission": {
    "menuIds": [1, 2, 5],
    "buttons": {"2": ["add", "edit"], "5": ["export"]}
  }
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| user | object | 当前用户，不含密码 |
| user.isAdmin | boolean | 是否超级管理员 |
| user.roleIds | integer[] | 所属角色ID，按 ID 升序 |
| user.deptIds | integer[] | 所属部门ID，按 ID 升序 |
| permission.menuIds | integer[] | 可访问的菜单ID，已去重 |
| permission.buttons | object | 键为菜单ID（字符串），值为该菜单下可用的按钮名 |
