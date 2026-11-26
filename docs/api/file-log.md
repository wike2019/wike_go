# 文件日志

路径前缀 `/api/v1/file-logs`，代码见 `server/controller/fileLog.go`，前端调用见 `web/src/api/fileLog.ts`。

服务日志写在 `log_dir`（默认 `./logs`）下以日期命名的子目录中，如 `logs/2026-09-28/info.log`。每天的文件有 `debug.log`、`info.log`、`warn.log`（只记录对应级别）、`error.log`（error 及以上级别）和 `all.log`（全部已启用级别），debug 级别只在 `mode` 为 `debug` 时启用。日志行为 zap 输出的 JSON。接口只读，只能访问日志目录内、文件名形如 `xxx.log` 的普通文件。

### GET /api/v1/file-logs/dates

- 简介：查询有日志的日期
- 权限：登录 + API 授权

返回日志根目录下以日期（`YYYY-MM-DD`）命名的子目录，按日期倒序。日志目录不存在时返回空数组。

#### 请求参数

无

#### 请求示例

```http
GET /api/v1/file-logs/dates
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
["2026-09-28", "2026-09-27", "2026-09-25"]
```

### GET /api/v1/file-logs/files

- 简介：查询某天的日志文件
- 权限：登录 + API 授权

返回该日期目录下文件名匹配 `^[\w.-]+\.log$` 的普通文件（不含子目录和符号链接），按文件名升序。该日期目录不存在时返回空数组。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| date | query | string | 是 | 日期 | 格式 `YYYY-MM-DD`，须为合法日期 |

#### 请求示例

```http
GET /api/v1/file-logs/files?date=2026-09-28
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
[
  {"name": "all.log", "size": 1048576, "modTime": "2026-09-28T10:15:00+08:00"},
  {"name": "error.log", "size": 2048, "modTime": "2026-09-28T09:40:12+08:00"},
  {"name": "info.log", "size": 983040, "modTime": "2026-09-28T10:15:00+08:00"}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| name | string | 文件名 |
| size | integer | 文件大小（字节） |
| modTime | string | 最后修改时间 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 日期格式应为 2006-01-02 | `date` 缺失或不是合法的 `YYYY-MM-DD` 日期 |
| 404 | 记录不存在: 日志目录不存在 | 日志根目录 `log_dir` 不存在 |

### GET /api/v1/file-logs/content

- 简介：分段读取日志内容
- 权限：登录 + API 授权

从字节偏移 `end`（默认文件末尾）向前读取最多 `lines` 行完整日志，单次最多读取 4 MiB。返回区间 `[start, end)`：`start` 大于 0 时表示前面还有内容，把本次的 `start` 作为下一次的 `end` 即可继续向前翻页。未读到文件开头时会丢弃最前面不完整的一行，因此返回行数可能少于 `lines`。非 UTF-8 字节替换为 `\uFFFD`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| date | query | string | 是 | 日期 | 格式 `YYYY-MM-DD`，须为合法日期 |
| file | query | string | 是 | 文件名，如 `info.log` | 匹配 `^[\w.-]+\.log$` |
| end | query | integer | 否 | 从该字节偏移处向前读取，默认文件末尾 | 小于 0 或不小于文件大小时按文件末尾处理 |
| lines | query | integer | 否 | 最多读取行数，默认 500 | ≤ 0 时取默认值，超过 2000 按 2000 |

#### 请求示例

```http
GET /api/v1/file-logs/content?date=2026-09-28&file=info.log&lines=500
Authorization: Bearer <token>
```

#### 响应

直接返回数据：

```json
{
  "lines": [
    "{\"level\":\"info\",\"ts\":\"2026-09-28T10:14:58.120+0800\",\"caller\":\"kernel/http.go:88\",\"msg\":\"request\",\"path\":\"/api/v1/users\"}",
    "{\"level\":\"info\",\"ts\":\"2026-09-28T10:15:00.003+0800\",\"caller\":\"kernel/http.go:88\",\"msg\":\"request\",\"path\":\"/api/v1/menus/tree\"}"
  ],
  "start": 982800,
  "end": 983040,
  "size": 983040
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| lines | string[] | 按文件中的顺序排列的日志行，不含换行符；没有内容时为空数组 |
| start | integer | 返回内容在文件中的起始字节偏移，大于 0 表示还有更早的内容 |
| end | integer | 返回内容的结束字节偏移（不含） |
| size | integer | 文件当前大小（字节） |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 查询参数格式错误 | `end` 或 `lines` 不是整数 |
| 400 | 参数错误: 日期或文件名不合法 | `date` 不是合法日期，或 `file` 不匹配 `^[\w.-]+\.log$` |
| 404 | 记录不存在: 日志目录不存在 | 日志根目录 `log_dir` 不存在 |
| 404 | 记录不存在: 日志文件不存在 | 文件不存在或不是普通文件 |
