# SQL导出

路径前缀 `/api/v1/sql-templates`，代码见 `server/controller/sqlTemplate.go`、`server/controller/sqlTemplateParse.go`，模型见 `server/model/sqlTemplate.go`，前端调用见 `web/src/api/sqlTemplate.ts`。

模板保存在核心 SQLite 中，预览、导出和识别字段在业务 MySQL（配置项 `mysql`）的只读事务中执行。未启用 MySQL（`mysql.enabled` 为 `false`）时模板仍可维护，但预览、导出、识别字段三个接口在做任何其他校验之前直接返回：

```json
{"code": 400, "msg": "参数错误: 未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务", "data": null, "trace_id": ""}
```

这三个接口的 HTTP 写入截止时间为查询超时（`sql_export.timeout`，默认 5 分钟）加 2 分钟，反向代理读超时需覆盖该时长。

## SQL 与参数规则

- SQL 只能是一条以 `SELECT` 或 `WITH` 开头的查询，末尾分号可有可无；不能包含 `INTO`、`INSERT`、`UPDATE`、`DELETE`、`DROP`、`ALTER`、`CREATE`、`GRANT`、`REVOKE`、`CALL`（引号、反引号和注释中的除外），不能直接写 `?`，不支持 `/*! */` 注释。
- 参数写作 `{{参数名}}`，参数名以英文字母开头，仅含字母、数字、下划线，最长 64 个字符；同名参数可出现多次。占位符不能写在引号或注释里，执行时替换为 `?` 绑定。
- 参数类型 `type`：

| 类型 | 说明 | 取值要求 |
| --- | --- | --- |
| `string` | 文本 | 字符串或数字，去掉首尾空格后非空 |
| `number` | 数字 | 匹配 `^-?\d+(\.\d+)?$`；整数按 int64 绑定（可用于 `LIMIT`），其余按字符串绑定 |
| `date` | 日期 | `YYYY-MM-DD` |
| `datetime` | 日期时间 | `YYYY-MM-DD HH:mm:ss` |
| `select` | 字典下拉 | 须为 `dictType` 字典（已启用）中已启用字典项的 `value` |
| `list` | 多个值，用于 `IN ({{ids}})` | 非空数组，最多 1000 个，每项为非空字符串或数字，展开为多个 `?` |

所有参数执行时必填。

## 模板对象

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 模板ID |
| name | string | 模板名称，唯一 |
| sql | string | SQL 模板 |
| params | object[] | 参数配置，与 SQL 中的占位符一一对应 |
| params[].name | string | 参数名（占位符名） |
| params[].label | string | 显示名称，未填时为参数名 |
| params[].type | string | 参数类型，见上表 |
| params[].dictType | string | 字典类型，仅 `select` 类型返回 |
| params[].sort | integer | 排序 |
| columns | object[] | Excel 列名配置，没有时为空数组 |
| columns[].field | string | 查询结果中的字段名（忽略大小写，含 `AS` 别名） |
| columns[].title | string | 导出和预览时显示的列名 |
| remark | string | 备注 |
| createdBy | integer | 创建人用户ID |
| updatedAt | string | 更新时间 |

### GET /api/v1/sql-templates

- 简介：获取SQL模板列表
- 权限：登录 + API 授权

返回全部模板，按 ID 升序，不分页。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按名称或备注模糊搜索，首尾空格会被去掉 | |

#### 请求示例

```http
GET /api/v1/sql-templates?keyword=订单
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字段见上文「模板对象」：

```json
[
  {
    "id": 1,
    "name": "订单明细",
    "sql": "SELECT id, order_no, amount, status, created_at FROM orders WHERE created_at >= {{start}} AND status = {{status}} AND shop_id IN ({{shops}})",
    "params": [
      {"name": "start", "label": "开始时间", "type": "datetime", "sort": 0},
      {"name": "status", "label": "订单状态", "type": "select", "dictType": "order_status", "sort": 1},
      {"name": "shops", "label": "店铺ID", "type": "list", "sort": 2}
    ],
    "columns": [{"field": "order_no", "title": "订单号"}, {"field": "amount", "title": "金额"}],
    "remark": "财务月结使用",
    "createdBy": 1,
    "updatedAt": "2026-09-28T10:00:00+08:00"
  }
]
```

### POST /api/v1/sql-templates

- 简介：新增SQL模板
- 权限：登录 + API 授权

`name`、`sql`、`remark`、`params[].name`、`params[].label`、`params[].dictType`、`columns[].field`、`columns[].title` 首尾空格会被去掉。非 `select` 类型的 `dictType` 会被清空；`field` 和 `title` 都为空的列名配置会被丢弃。创建人为当前用户，请求体中的 `id`、`createdBy` 被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 模板名称 | 1–64 个字符，不能与其他模板重名 |
| sql | body | string | 是 | SQL 模板 | 最长 65535 字节，符合上文「SQL 与参数规则」 |
| params | body | object[] | 否 | 参数配置 | 须与 SQL 中的占位符一一对应，SQL 无占位符时可省略 |
| params[].name | body | string | 是 | 参数名 | 须在 SQL 中出现，不能重复 |
| params[].label | body | string | 否 | 显示名称，默认为参数名 | 最多 32 个字符 |
| params[].type | body | string | 是 | 参数类型 | `string`、`number`、`date`、`datetime`、`select`、`list` |
| params[].dictType | body | string | 否 | 字典类型，`select` 类型必填 | 匹配 `^[a-zA-Z][a-zA-Z0-9_]{0,63}$`，且字典存在 |
| params[].sort | body | integer | 否 | 排序 | |
| columns | body | object[] | 否 | Excel 列名配置 | 最多 500 个 |
| columns[].field | body | string | 否 | 字段名 | 最多 64 个字符，忽略大小写不可重复；填了 `title` 时必填 |
| columns[].title | body | string | 否 | 列名 | 最多 64 个字符；填了 `field` 时必填 |
| remark | body | string | 否 | 备注 | 最多 255 个字符 |

#### 请求示例

```http
POST /api/v1/sql-templates
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "订单明细",
  "sql": "SELECT id, order_no, amount FROM orders WHERE created_at >= {{start}} AND shop_id IN ({{shops}})",
  "params": [
    {"name": "start", "label": "开始时间", "type": "datetime", "sort": 0},
    {"name": "shops", "label": "店铺ID", "type": "list", "sort": 1}
  ],
  "columns": [{"field": "order_no", "title": "订单号"}],
  "remark": "财务月结使用"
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
| 400 | 参数错误: 模板名称不能为空 | `name` 为空 |
| 400 | 参数错误: 模板名称不能超过64个字符 | `name` 超长 |
| 400 | 参数错误: SQL 不能为空 | `sql` 为空 |
| 400 | 参数错误: SQL 不能超过65535个字节 | `sql` 超长 |
| 400 | 参数错误: 备注不能超过255个字符 | `remark` 超长 |
| 400 | 参数错误: 只支持以 SELECT 或 WITH 开头的查询语句 | 首个关键字不是 `SELECT`/`WITH`，或占位符出现在首个关键字之前 |
| 400 | 参数错误: SQL 只能包含一条语句 | 分号后还有内容 |
| 400 | 参数错误: SQL 只能用于查询，不允许使用 DELETE | 包含禁用关键字（提示中为实际关键字） |
| 400 | 参数错误: SQL 中的引号未闭合 | 引号或反引号未闭合 |
| 400 | 参数错误: SQL 中的注释未闭合 | `/*` 未闭合 |
| 400 | 参数错误: 不支持 /*! */ 形式的注释 | 使用了 MySQL 可执行注释 |
| 400 | 参数错误: 占位符不要加引号，参数会按类型自动绑定 | 引号内出现 `{{name}}` |
| 400 | 参数错误: 占位符不能写在注释里 | 注释内出现 `{{name}}` |
| 400 | 参数错误: 占位符 {{ 未闭合 | `{{` 没有对应的 `}}` |
| 400 | 参数错误: 占位符「1a」无效，参数名需以英文字母开头，仅包含字母、数字和下划线 | 参数名不合法 |
| 400 | 参数错误: 请使用 {{参数名}} 作为占位符，不要直接写 ? | SQL 中直接写了 `?` |
| 400 | 参数错误: 参数「start」在 SQL 中不存在 | `params` 中有 SQL 未使用的参数 |
| 400 | 参数错误: 参数「start」重复 | 同名参数配置了多次 |
| 400 | 参数错误: 参数「start」的类型无效 | `type` 不在可选值内 |
| 400 | 参数错误: 参数「start」的名称不能超过32个字符 | `label` 超长 |
| 400 | 参数错误: 参数「订单状态」需选择字典 | `select` 类型的 `dictType` 为空或格式不合法 |
| 400 | 参数错误: 缺少参数「start」的配置 | SQL 中的占位符没有对应的参数配置 |
| 400 | 参数错误: 列名配置不能超过500个 | `columns` 超过 500 个 |
| 400 | 参数错误: 请填写列名「订单号」对应的字段名 | 只填了 `title` |
| 400 | 参数错误: 请填写字段「order_no」的列名 | 只填了 `field` |
| 400 | 参数错误: 字段名「…」不能超过64个字符 | `field` 超长 |
| 400 | 参数错误: 字段「order_no」的列名不能超过64个字符 | `title` 超长 |
| 400 | 参数错误: 字段「order_no」的列名重复配置 | `field` 忽略大小写重复 |
| 400 | 参数错误: 参数「订单状态」的字典「order_status」不存在 | `dictType` 对应的字典不存在 |
| 400 | 参数错误: 模板名称「订单明细」已存在 | 名称重复 |

### PUT /api/v1/sql-templates/:id

- 简介：编辑SQL模板
- 权限：登录 + API 授权

整体覆盖模板，请求体字段、规整规则与校验同 [`POST /api/v1/sql-templates`](#post-apiv1sql-templates)，创建人不变。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 模板ID | > 0 |
| name 等 | body | | | 同新增接口 | 同新增接口；重名检查排除自身 |

#### 请求示例

```http
PUT /api/v1/sql-templates/1
Authorization: Bearer <token>
Content-Type: application/json

{"name": "订单明细", "sql": "SELECT id, order_no, amount FROM orders WHERE created_at >= {{start}}", "params": [{"name": "start", "label": "开始时间", "type": "datetime", "sort": 0}], "columns": [], "remark": ""}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 模板ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 模板不存在 | ID 不存在（先于请求体校验） |
| 400 | 参数错误: 请求体格式错误 等 | 同新增接口 |

### DELETE /api/v1/sql-templates/:id

- 简介：删除SQL模板
- 权限：登录 + API 授权

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 模板ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/sql-templates/1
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
| 400 | 参数错误: 模板ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 模板不存在 | ID 不存在 |

### POST /api/v1/sql-templates/:id/preview

- 简介：预览SQL模板数据
- 权限：登录 + API 授权

按请求参数执行模板，最多返回前 50 行。表头按模板的列名配置转换。单元格取值规则与导出一致：超过 15 位的整数和 DECIMAL 返回字符串，DATE 列为 `YYYY-MM-DD`，其他时间为 `YYYY-MM-DD HH:mm:ss`，`NULL` 为 `null`。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 模板ID | > 0 |
| params | body | object | 视模板而定 | 键为参数名，值为取值；`list` 类型为数组，其余为字符串或数字 | 模板的每个参数都必填，取值规则见上文；多余的键被忽略。模板没有参数时请求体可为空 |

#### 请求示例

```http
POST /api/v1/sql-templates/1/preview
Authorization: Bearer <token>
Content-Type: application/json

{"params": {"start": "2026-09-01 00:00:00", "status": "paid", "shops": [101, 102]}}
```

#### 响应

直接返回数据：

```json
{
  "columns": ["id", "订单号", "金额", "status", "created_at"],
  "rows": [
    [1, "SO202609010001", 199.5, "paid", "2026-09-01 08:30:00"],
    [2, "SO202609010002", "12345678901234567.89", "paid", "2026-09-01 09:10:00"]
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| columns | string[] | 表头 |
| rows | array[] | 每行与 `columns` 一一对应 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务 | 未启用 MySQL |
| 400 | 参数错误: 模板ID无效 | `id` 非正整数 |
| 404 | 记录不存在: 模板不存在 | ID 不存在 |
| 400 | 参数错误: 请求体格式错误 | 请求体非空且不是合法 JSON |
| 400 | 参数错误: 请填写「开始时间」 | 参数缺失、为空，或不是字符串/数字（`list` 为空数组或不是数组） |
| 400 | 参数错误: 「店铺ID」最多 1000 个值 | `list` 超过 1000 个 |
| 400 | 参数错误: 「店铺ID」包含无效的值 | `list` 中有空值或非字符串/数字 |
| 400 | 参数错误: 「数量」必须是数字 | `number` 类型格式不符 |
| 400 | 参数错误: 「日期」的日期格式应为 YYYY-MM-DD | `date` 类型格式不符 |
| 400 | 参数错误: 「开始时间」的时间格式应为 YYYY-MM-DD HH:mm:ss | `datetime` 类型格式不符 |
| 400 | 参数错误: 「订单状态」的取值不在字典中 | `select` 类型的取值不是该字典中启用的字典项 |
| 400 | 参数错误: 查询超时（超过 5m0s），请缩小查询范围 | 查询超过 `sql_export.timeout` |
| 400 | 参数错误: SQL 执行失败：… | MySQL 执行出错，后接数据库错误信息 |

### POST /api/v1/sql-templates/:id/export

- 简介：按SQL模板导出数据
- 权限：登录 + API 授权

按请求参数执行模板并导出为 xlsx。全部结果先写入工作表（超出内存阈值时落到临时文件），查询成功后才开始写出响应，因此查询中的错误仍以 JSON 返回。超过 `sql_export.max_rows`（默认 200000，最大 1048575）行时报错，不截断。

工作表为 `Sheet1`，第一行为加粗表头（按列名配置转换），列宽 18。单元格取值：超过 15 位的整数和 DECIMAL 写成文本，DATE 列为 `YYYY-MM-DD`，其他时间为 `YYYY-MM-DD HH:mm:ss`，超过单元格上限（32767 个字符）的文本被截断。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 模板ID | > 0 |
| params | body | object | 视模板而定 | 同 [预览接口](#post-apiv1sql-templatesidpreview) | 同预览接口 |

#### 请求示例

```http
POST /api/v1/sql-templates/1/export
Authorization: Bearer <token>
Content-Type: application/json

{"params": {"start": "2026-09-01 00:00:00", "status": "paid", "shops": [101, 102]}}
```

#### 响应

文件下载，响应头：

```http
HTTP/1.1 200 OK
Content-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
Content-Disposition: attachment; filename="export.xlsx"; filename*=UTF-8''%E8%AE%A2%E5%8D%95%E6%98%8E%E7%BB%86_20260928.xlsx
```

响应体为 xlsx 文件内容。文件名为「模板名_yyyyMMdd.xlsx」（服务器当天日期），模板名中的 `/\:*?"<>|` 和控制字符替换为 `_`；`filename` 固定为 `export.xlsx`，供不支持 `filename*` 的客户端使用。失败时返回 JSON 错误（HTTP 200），客户端需按 `Content-Type` 区分。

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务 | 未启用 MySQL |
| 400 | 参数错误: 模板ID无效 等 | 同预览接口 |
| 400 | 参数错误: SQL 执行失败：导出结果超过 200000 行，请缩小查询范围 | 结果行数超过 `sql_export.max_rows`（数字为配置值） |

### POST /api/v1/sql-templates/columns

- 简介：识别SQL的结果字段
- 权限：登录 + API 授权

解析 SQL 并返回查询结果的字段名，不读取数据：参数中 `number` 类型绑定 0、`list` 类型绑定一个 NULL、其余绑定 NULL，并包一层 `SELECT * FROM (...) AS t LIMIT 0` 子查询执行。用于编辑模板时自动列出「Excel列名」。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| sql | body | string | 是 | SQL 模板，首尾空格会被去掉 | 符合上文「SQL 与参数规则」 |
| params | body | object[] | 否 | 参数配置，只用到 `name` 和 `type`；未配置的参数绑定 NULL | |
| params[].name | body | string | 否 | 参数名 | |
| params[].type | body | string | 否 | 参数类型 | |

#### 请求示例

```http
POST /api/v1/sql-templates/columns
Authorization: Bearer <token>
Content-Type: application/json

{"sql": "SELECT o.id, o.order_no AS no, s.name FROM orders o JOIN shops s ON s.id = o.shop_id WHERE o.id > {{minId}}", "params": [{"name": "minId", "type": "number"}]}
```

#### 响应

直接返回数据，为结果字段名（含 `AS` 别名），按结果顺序：

```json
["id", "no", "name"]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 未启用 MySQL，请修改配置文件：将 mysql.enabled 设为 true 并填写连接信息后重启服务 | 未启用 MySQL |
| 400 | 参数错误: 请求体格式错误 | 请求体为空或不是合法 JSON |
| 400 | 参数错误: 只支持以 SELECT 或 WITH 开头的查询语句 等 | SQL 解析失败，消息同新增接口中的 SQL 校验（`sql` 为空时为此条） |
| 400 | 参数错误: 查询结果中有重名字段，请用 AS 起不同的别名：… | 结果字段重名（MySQL 错误 1060），后接数据库错误信息 |
| 400 | 参数错误: 查询超时（超过 5m0s），请缩小查询范围 | 查询超过 `sql_export.timeout` |
| 400 | 参数错误: SQL 执行失败：… | MySQL 执行出错 |
