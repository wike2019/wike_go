# 视频会议

路径前缀 `/api/v1/meeting`，代码见 `server/controller/meeting.go`、`server/meeting/`（房间与信令），前端调用见 `web/src/api/meeting.ts`、`web/src/composables/useMeeting.ts`，类型见 `web/src/types/meeting.ts`。

会议基于 WebRTC 全连接（mesh），服务端只负责房间管理和信令转发，不经手音视频流。房间保存在服务进程内存中：服务重启后会议全部结束，多实例部署时同一房间的连接必须落在同一实例。

- 会议号为 9 位数字字符串（`100000000`–`999999999`）。
- 每个房间最多 10 人；全服务最多 200 个进行中的会议，每人最多同时主持 5 个。
- 无人的房间保留 10 分钟，期间可重新进入，之后自动回收。
- 入会流程：调用 [`POST /api/v1/meeting/rooms/:id/ticket`](#post-apiv1meetingroomsidticket) 换取一次性凭证，30 秒内用它连接 [`GET /api/v1/meeting/ws`](#get-apiv1meetingws)。浏览器的 WebSocket 无法携带 `Authorization` 头，因此信令连接凭凭证而非 Token 鉴权。
- 用户显示名取昵称，没有昵称时取用户名。

## 会议信息

以下接口返回的会议对象（`RoomInfo`）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | string | 9 位数字会议号 |
| name | string | 会议名称 |
| hostId | integer | 主持人（创建人）用户ID |
| hostName | string | 主持人显示名 |
| createdAt | string | 创建时间 |
| count | integer | 当前在会人数 |
| capacity | integer | 人数上限，当前为 10 |

### GET /api/v1/meeting/rooms

- 简介：查询进行中的会议
- 权限：登录 + API 授权

返回全部进行中的会议（包括暂时无人、尚未回收的房间），最新创建的在前，不分页。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/meeting/rooms
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字段见上文「会议信息」：

```json
[
  {"id": "482913756", "name": "周例会", "hostId": 2, "hostName": "张三", "createdAt": "2026-09-28T10:00:00+08:00", "count": 3, "capacity": 10}
]
```

### POST /api/v1/meeting/rooms

- 简介：创建会议
- 权限：登录 + API 授权

创建人成为主持人。创建后房间为空，需再换取入会凭证进入。请求体可以为空。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 否 | 会议名称，首尾空格会被去掉；为空时为「<显示名>的会议」 | 最多 32 个字符 |

#### 请求示例

```http
POST /api/v1/meeting/rooms
Authorization: Bearer <token>
Content-Type: application/json

{"name": "周例会"}
```

#### 响应

直接返回数据，为新建的会议：

```json
{"id": "482913756", "name": "周例会", "hostId": 2, "hostName": "张三", "createdAt": "2026-09-28T10:00:00+08:00", "count": 0, "capacity": 10}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体非空且不是合法 JSON |
| 400 | 参数错误: 会议名称不能超过32个字符 | 名称（含默认名称）超过 32 个字符 |
| 400 | 参数错误: 进行中的会议过多，请先结束不再使用的会议 | 全服务已有 200 个会议，或当前用户已主持 5 个 |

### GET /api/v1/meeting/rooms/:id

- 简介：获取会议信息
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | string | 是 | 会议号 | |

#### 请求示例

```http
GET /api/v1/meeting/rooms/482913756
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字段见上文「会议信息」：

```json
{"id": "482913756", "name": "周例会", "hostId": 2, "hostName": "张三", "createdAt": "2026-09-28T10:00:00+08:00", "count": 3, "capacity": 10}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 会议不存在或已结束 | 会议号不存在、已结束或已被回收 |

### DELETE /api/v1/meeting/rooms/:id

- 简介：结束会议（仅主持人）
- 权限：登录 + API 授权；仅主持人（超级管理员也不能结束他人的会议）

结束后房间立即删除，所有在会者收到信令消息 `ended`（`msg` 为「主持人已结束会议」）后被断开。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | string | 是 | 会议号 | |

#### 请求示例

```http
DELETE /api/v1/meeting/rooms/482913756
Authorization: Bearer <token>
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "会议已结束", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 会议不存在或已结束 | 会议号不存在或已结束 |
| 400 | 参数错误: 只有主持人可以结束会议 | 当前用户不是主持人 |

### POST /api/v1/meeting/rooms/:id/ticket

- 简介：获取入会凭证
- 权限：登录 + API 授权

签发一次性入会凭证，30 秒内有效，使用一次即作废。凭证绑定会议号和当前用户。会议已满时，已在会中的同一账号仍可签发（用于换页面重新进入，旧连接会被踢出）。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | string | 是 | 会议号 | |

#### 请求示例

```http
POST /api/v1/meeting/rooms/482913756/ticket
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "ticket": "9c1f0e6ab4d2...（48 位十六进制）",
  "iceServers": [
    {"urls": ["stun:stun.example.com:3478"]},
    {"urls": ["turn:turn.example.com:3478"], "username": "<turn-user>", "credential": "<turn-credential>"}
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| ticket | string | 入会凭证，48 位十六进制字符串，用于连接信令 WebSocket |
| iceServers | object[] | 与浏览器 `RTCIceServer` 结构一致，直接传给 `RTCPeerConnection`；取自配置 `meeting.ice_servers`，未配置时为两个公共 STUN 服务器 |
| iceServers[].urls | string[] | STUN/TURN 地址 |
| iceServers[].username | string | TURN 用户名，未配置时不返回 |
| iceServers[].credential | string | TURN 密码，未配置时不返回 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 会议不存在或已结束 | 会议号不存在或已结束 |
| 400 | 参数错误: 会议人数已满，最多支持10人 | 会议已满 10 人且当前用户不在会中 |

### GET /api/v1/meeting/ws

- 简介：会议信令连接（凭入会凭证连接，无需单独授权）
- 权限：公开；凭入会凭证 `ticket` 鉴权

WebSocket 信令连接。鉴权中间件放行该路由，服务端在协议升级前校验并作废凭证，凭证对应的用户即参会身份。连接建立后阻塞到断开；断开即离开会议，其他人收到 `leave`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| ticket | query | string | 是 | [`POST /api/v1/meeting/rooms/:id/ticket`](#post-apiv1meetingroomsidticket) 返回的凭证 | 签发后 30 秒内有效，只能使用一次 |

#### 请求示例

```http
GET /api/v1/meeting/ws?ticket=9c1f0e6ab4d2...
Connection: Upgrade
Upgrade: websocket
Sec-WebSocket-Version: 13
Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==
```

前端地址由 `meetingSocketUrl(ticket)` 生成：与 API 同源，`https` 页面使用 `wss://`，其余使用 `ws://`，如 `wss://example.com/api/v1/meeting/ws?ticket=...`。

#### 握手

- 校验通过后返回 `101 Switching Protocols`。不校验 `Origin`，也不需要 Cookie 或 `Authorization` 头。
- 凭证缺失、不存在、已使用或已过期时不升级，返回 **HTTP 401** JSON：`{"code": 401, "msg": "入会凭证无效或已过期，请重新加入", "trace_id": ""}`。浏览器 WebSocket 只会看到连接失败，需重新获取凭证。
- 凭证有效但请求不是合法的 WebSocket 升级请求时，凭证已被作废，由 WebSocket 库直接返回 HTTP 400。
- 升级成功后若会议已结束或已满，服务端发送一条 `rejected` 消息后关闭连接，客户端不应自动重连。
- 同一账号再次进入同一会议时，旧连接收到 `kicked`（「您已在其他页面加入该会议」）后被断开，其他人会先收到旧连接的 `leave`。

#### 连接约定

- 消息均为 JSON 文本帧，格式为 `{"type": "...", "to": "...", "from": "...", "data": ...}`，`to` 只出现在客户端发送的 `signal` 中，`from` 为发送方参会者ID（`PeerInfo.id`，每次连接随机生成的 16 位十六进制字符串）。
- 单条消息最大 64 KiB，超过时连接被关闭。无法解析的 JSON 和未知类型会被忽略。
- 服务端每 25 秒发送一次 Ping；60 秒内未收到 Pong 视为断线（浏览器会自动回复 Pong）。
- 全部客户端消息限速 100 条/秒（突发 400 条），超过时收到 `error`（「消息发送过于频繁」）后被断开；聊天另限 2 条/秒（突发 5 条）。
- 服务端发送队列积压超过 256 条（客户端过慢）时断开连接。

参会者对象 `PeerInfo`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | string | 参会者ID，本次连接唯一，信令中的 `to`、`from` 使用它 |
| userId | integer | 用户ID |
| name | string | 显示名 |
| isHost | boolean | 是否主持人 |
| joinedAt | string | 入会时间 |
| state | object | 音视频状态 `MediaState`，见下文 `state` 消息 |

#### 客户端消息

| type | 字段 | 说明 |
| --- | --- | --- |
| `signal` | `to`：目标参会者ID；`data`：任意 JSON | 转发给同一会议中的 `to`，服务端不解析 `data`。前端约定 `data` 为 `{"description": RTCSessionDescriptionInit}` 或 `{"candidate": RTCIceCandidateInit}`。`to` 为空、`data` 为空、目标不存在或是自己时忽略 |
| `state` | `data`：`MediaState` | 更新自己的音视频状态，广播给所有人（含自己）。`streamId`、`screenStreamId` 超过 64 字节或格式错误时忽略 |
| `chat` | `data.text`：string | 会内文字聊天，去掉首尾空格和非法 UTF-8 后为空或超过 500 个字符时忽略；广播给所有人（含自己） |
| `end` | 无 | 主持人结束会议，效果同 [`DELETE /api/v1/meeting/rooms/:id`](#delete-apiv1meetingroomsid)；非主持人收到 `error`「只有主持人可以结束会议」 |

`MediaState`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| audio | boolean | 麦克风是否开启 |
| video | boolean | 摄像头是否开启 |
| screen | boolean | 是否在共享屏幕；同一时间只允许一人共享 |
| streamId | string | 摄像头 `MediaStream.id`，接收端用于区分流，最长 64 字节 |
| screenStreamId | string | 屏幕共享 `MediaStream.id`，最长 64 字节 |

示例：

```json
{"type": "signal", "to": "a1b2c3d4e5f60718", "data": {"description": {"type": "offer", "sdp": "v=0\r\n..."}}}
{"type": "state", "data": {"audio": true, "video": false, "screen": false, "streamId": "7f3c9e2a-...", "screenStreamId": ""}}
{"type": "chat", "data": {"text": "大家好"}}
{"type": "end"}
```

#### 服务端消息

| type | 字段 | 说明 |
| --- | --- | --- |
| `welcome` | `data.self`：自己的 `PeerInfo`；`data.room`：`RoomInfo`；`data.peers`：其他在会者 `PeerInfo[]`，按入会时间升序 | 入会成功后的第一条消息 |
| `join` | `data`：新成员的 `PeerInfo` | 有人入会，发给其他人 |
| `leave` | `from`：离开者ID | 有人离开或断线 |
| `signal` | `from`：发送方ID；`data`：原样转发 | 其他参会者发来的信令 |
| `state` | `from`：参会者ID；`data`：`MediaState` | 参会者状态变化（包括自己） |
| `chat` | `from`：发送方ID；`data.name`、`data.text`、`data.time` | 聊天消息，`time` 为服务端时间 |
| `screen-denied` | `data.msg`：如「张三 正在共享屏幕」 | 已有他人在共享屏幕，本次共享被拒绝；随后广播的 `state` 中 `screen` 为 `false` |
| `error` | `data.msg` | 操作失败：「只有主持人可以结束会议」「发送太频繁，请稍后再试」「消息发送过于频繁」（随后断开） |
| `rejected` | `data.msg`：「会议不存在或已结束」或「会议人数已满，最多支持10人」 | 入会被拒绝，随后断开，不应自动重连 |
| `kicked` | `data.msg`：「您已在其他页面加入该会议」 | 同一账号在别处入会，随后断开 |
| `ended` | `data.msg`：「主持人已结束会议」或「服务已关闭」 | 会议结束或服务停止，随后断开 |

示例：

```json
{"type": "welcome", "data": {"self": {"id": "0f1e2d3c4b5a6978", "userId": 2, "name": "张三", "isHost": true, "joinedAt": "2026-09-28T10:00:05+08:00", "state": {"audio": false, "video": false, "screen": false, "streamId": "", "screenStreamId": ""}}, "room": {"id": "482913756", "name": "周例会", "hostId": 2, "hostName": "张三", "createdAt": "2026-09-28T10:00:00+08:00", "count": 2, "capacity": 10}, "peers": [{"id": "a1b2c3d4e5f60718", "userId": 3, "name": "李四", "isHost": false, "joinedAt": "2026-09-28T10:00:02+08:00", "state": {"audio": true, "video": true, "screen": false, "streamId": "7f3c9e2a-...", "screenStreamId": ""}}]}}
{"type": "leave", "from": "a1b2c3d4e5f60718"}
{"type": "chat", "from": "0f1e2d3c4b5a6978", "data": {"name": "张三", "text": "大家好", "time": "2026-09-28T10:01:00+08:00"}}
{"type": "ended", "data": {"msg": "主持人已结束会议"}}
```

#### 响应

WebSocket：升级成功后返回 `101 Switching Protocols`，之后按上述消息格式双向通信。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 401 | 入会凭证无效或已过期，请重新加入 | HTTP 401，凭证缺失、不存在、已使用或已过期 |
