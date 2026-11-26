# 登录日志

路径前缀 `/api/v1/login-logs`，代码见 `server/controller/loginLog.go`，前端调用见 `web/src/api/loginLog.ts`，类型见 `web/src/types/loginLog.ts`。

登录日志由 [`POST /api/v1/auth/login`](./auth.md) 和 [`POST /api/v1/auth/login/verify`](./auth.md) 写入，只读，没有删除接口。请求体格式错误、用户名或密码为空、超长，IP 被封禁（429），新登录地点验证码发送过于频繁，以及验证码确认时凭据无效（「验证码已失效，请重新登录」）的请求不记录；其余每次尝试都会记录。`message` 取值：

| message | success | 场景 |
| --- | --- | --- |
| 登录成功 | true | 常用地点登录成功 |
| 用户名或密码错误 | false | 用户不存在或密码错误 |
| 账号已被禁用 | false | 账号已禁用 |
| 新登录地点，已发送邮箱验证码 | false | 新登录地点，等待邮箱验证 |
| 新登录地点，验证码邮件发送失败 | false | 验证码邮件发送失败 |
| 新登录地点，验证码错误 | false | 验证码错误 |
| 新登录地点，验证码错误次数过多，请重新登录 | false | 验证码错误达到 5 次 |
| 新登录地点，验证期间账号状态已变化 | false | 验证期间账号被删除、禁用或重置密码 |
| 新登录地点，邮箱验证通过，登录成功 | true | 邮箱验证通过 |

登录日志不受数据范围限制，被授权的账号可以看到所有账号（包括超级管理员）的登录记录。

### GET /api/v1/login-logs

- 简介：分页查询登录日志
- 权限：登录 + API 授权

按 `id` 倒序（最新在前）分页返回。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| page | query | integer | 否 | 页码 | 见 README「分页」 |
| count | query | integer | 否 | 每页条数 | 见 README「分页」 |
| username | query | string | 否 | 按用户名模糊搜索，首尾空格会被去掉 | |
| success | query | boolean | 否 | 按是否成功过滤，省略表示不限 | `true`/`false`（也接受 `1`/`0` 等 Go 布尔写法） |
| startTime | query | string | 否 | 登录时间下限（含），按服务器本地时区解析 | 格式 `YYYY-MM-DD HH:mm:ss` |
| endTime | query | string | 否 | 登录时间上限（含），按服务器本地时区解析 | 格式 `YYYY-MM-DD HH:mm:ss` |

#### 请求示例

```http
GET /api/v1/login-logs?page=1&count=10&username=admin&success=false
Authorization: Bearer <token>
```

#### 响应

分页列表：

```json
{
  "code": 200,
  "data": [
    {
      "id": 56,
      "createdAt": "2026-09-28T09:30:00+08:00",
      "userId": 1,
      "username": "admin",
      "ip": "203.0.113.5",
      "success": false,
      "message": "用户名或密码错误",
      "userAgent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605.1.15"
    }
  ],
  "page": {"sumPage": 1, "sumCount": 1, "page": 1, "count": 10},
  "traceId": ""
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 日志ID |
| createdAt | string | 登录时间 |
| userId | integer | 用户ID，账号不存在时为 0 |
| username | string | 用户名；账号密码登录为提交的原值（已去掉首尾空格），验证码确认为账号当前用户名 |
| ip | string | 客户端 IP |
| success | boolean | 是否登录成功 |
| message | string | 结果说明，取值见上表 |
| userAgent | string | 浏览器 User-Agent |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `success` 不是布尔值 |
| 400 | 参数错误: 时间格式应为 2006-01-02 15:04:05 | `startTime` 或 `endTime` 格式错误（`msg` 中的时间为 Go 的格式模板，原样返回） |
