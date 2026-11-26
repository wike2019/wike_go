# 字典管理

路径前缀 `/api/v1/dictionaries`，代码见 `server/controller/dictionary.go` 的 `DictionaryController`，前端调用见 `web/src/api/dictionary.ts`，类型见 `web/src/types/dictionary.ts`。字典项的增删改见 [字典项管理](./dictionary-detail.md)。

数据范围：字典按创建人（`createdBy`）所在部门归属。普通账号只能看到和操作「创建人属于自己数据范围内的部门」或「本人创建」的字典；超出范围的字典一律视为不存在，返回「记录不存在: 字典不存在」。`createdBy` 为 0（历史数据或系统创建）的字典只有「全部数据」权限的账号和超级管理员可见。

字典类型编码 `type` 全局唯一（不受数据范围限制），业务代码按它获取字典项。

字典对象字段：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 字典ID |
| name | string | 字典名称 |
| type | string | 字典类型编码 |
| enabled | boolean | 是否启用；禁用后 [`GET /api/v1/dictionaries/options/:type`](#get-apiv1dictionariesoptionstype) 返回空列表 |
| sort | integer | 排序，升序 |
| remark | string | 备注 |
| createdBy | integer | 创建人用户ID，只读 |

新增和编辑共用的字段校验（`checkDictionary`，按顺序，首个不满足的返回）：

| 字段 | 约束 |
| --- | --- |
| name | 去掉首尾空白后不能为空，最多 32 个字符 |
| type | 去掉首尾空白后需匹配 `^[a-zA-Z][a-zA-Z0-9_]{0,63}$`（英文字母开头，仅字母、数字、下划线，最长 64），且全局唯一 |
| remark | 去掉首尾空白后最多 255 个字符 |

### GET /api/v1/dictionaries

- 简介：获取字典列表
- 权限：登录 + API 授权；受数据范围限制

返回全部可见字典，不分页，按 `sort`、`id` 升序。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| keyword | query | string | 否 | 按字典名称或类型编码模糊搜索，首尾空格会被去掉 | |

#### 请求示例

```http
GET /api/v1/dictionaries?keyword=gender
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为字典对象数组，没有数据时为 `[]`：

```json
[
  {"id": 1, "name": "性别", "type": "gender", "enabled": true, "sort": 1, "remark": "", "createdBy": 1}
]
```

### POST /api/v1/dictionaries

- 简介：新增字典
- 权限：登录 + API 授权

创建人记为当前用户。请求体中的 `id`、`createdBy` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 字典名称，首尾空白会被去掉 | 最多 32 个字符 |
| type | body | string | 是 | 字典类型编码，首尾空白会被去掉 | `^[a-zA-Z][a-zA-Z0-9_]{0,63}$`，全局唯一 |
| enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| sort | body | integer | 否 | 排序 | 省略为 0 |
| remark | body | string | 否 | 备注，首尾空白会被去掉 | 最多 255 个字符 |

#### 请求示例

```http
POST /api/v1/dictionaries
Authorization: Bearer <token>
Content-Type: application/json

{"name": "性别", "type": "gender", "enabled": true, "sort": 1, "remark": ""}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "新增成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 字典名称不能为空 | `name` 为空 |
| 400 | 参数错误: 字典名称不能超过32个字符 | `name` 超长 |
| 400 | 参数错误: 字典类型需以英文字母开头，仅包含字母、数字和下划线，且不超过64个字符 | `type` 为空或格式不符 |
| 400 | 参数错误: 备注不能超过255个字符 | `remark` 超长 |
| 400 | 参数错误: 字典类型「gender」已存在 | `type` 与已有字典重复（包括数据范围外的字典） |

### PUT /api/v1/dictionaries/:id

- 简介：编辑字典
- 权限：登录 + API 授权；受数据范围限制

全量覆盖字典字段，省略的字段按零值保存（如省略 `enabled` 即禁用）。`createdBy` 保持不变。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典ID | > 0 |
| name | body | string | 是 | 字典名称 | 同新增 |
| type | body | string | 是 | 字典类型编码 | 同新增，与其他字典不重复 |
| enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| sort | body | integer | 否 | 排序 | 省略为 0 |
| remark | body | string | 否 | 备注 | 最多 255 个字符 |

#### 请求示例

```http
PUT /api/v1/dictionaries/1
Authorization: Bearer <token>
Content-Type: application/json

{"name": "性别", "type": "gender", "enabled": false, "sort": 1, "remark": "暂停使用"}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字典ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典不存在 | 字典不存在或超出数据范围 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 字典类型「gender」已存在 | `type` 与其他字典重复 |

字段校验错误同 [`POST /api/v1/dictionaries`](#post-apiv1dictionaries)。

### DELETE /api/v1/dictionaries/:id

- 简介：删除字典
- 权限：登录 + API 授权；受数据范围限制

在同一事务中删除字典及其全部字典项。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/dictionaries/1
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
| 400 | 参数错误: 字典ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典不存在 | 字典不存在、已删除或超出数据范围 |

### GET /api/v1/dictionaries/:id/details

- 简介：获取字典项列表
- 权限：登录 + API 授权；受数据范围限制

返回该字典的全部字典项（包括已禁用的），不分页，按 `sort`、`id` 升序。供字典管理页面使用，业务页面请用 [`GET /api/v1/dictionaries/options/:type`](#get-apiv1dictionariesoptionstype)。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典ID | > 0 |

#### 请求示例

```http
GET /api/v1/dictionaries/1/details
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为字典项数组，没有数据时为 `[]`：

```json
[
  {"id": 1, "dictionaryId": 1, "label": "男", "value": "1", "extend1": "", "extend2": "", "enabled": true, "sort": 1},
  {"id": 2, "dictionaryId": 1, "label": "女", "value": "2", "extend1": "", "extend2": "", "enabled": false, "sort": 2}
]
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | integer | 字典项ID |
| dictionaryId | integer | 所属字典ID |
| label | string | 展示值 |
| value | string | 字典值，同一字典内唯一 |
| extend1 | string | 扩展值 1，含义由使用方约定 |
| extend2 | string | 扩展值 2，含义由使用方约定 |
| enabled | boolean | 是否启用 |
| sort | integer | 排序，升序 |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字典ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典不存在 | 字典不存在或超出数据范围 |

### GET /api/v1/dictionaries/:id/export

- 简介：导出字典
- 权限：登录 + API 授权；受数据范围限制

**不是文件下载**：接口以 JSON 直接返回字典文件内容（`Content-Type: application/json; charset=utf-8`，没有 `Content-Disposition`）。前端 `web/src/views/system/dictionary/index.vue` 把它格式化（缩进 2 空格）后在浏览器端保存为 `dictionary_<type>.json`。导出内容不含任何 ID 和创建人，可直接用于 [`POST /api/v1/dictionaries/import`](#post-apiv1dictionariesimport)。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典ID | > 0 |

#### 请求示例

```http
GET /api/v1/dictionaries/1/export
Authorization: Bearer <token>
```

#### 响应

直接返回数据，字典项包括已禁用的，按 `sort`、`id` 升序：

```json
{
  "name": "性别",
  "type": "gender",
  "enabled": true,
  "sort": 1,
  "remark": "",
  "details": [
    {"label": "男", "value": "1", "extend1": "", "extend2": "", "enabled": true, "sort": 1},
    {"label": "女", "value": "2", "extend1": "", "extend2": "", "enabled": true, "sort": 2}
  ]
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| name、type、enabled、sort、remark | | 同字典对象 |
| details | object[] | 字典项，没有时为 `[]` |
| details[].label、details[].value、details[].extend1、details[].extend2、details[].enabled、details[].sort | | 同字典项对象，不含 `id`、`dictionaryId` |

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字典ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典不存在 | 字典不存在或超出数据范围 |

### POST /api/v1/dictionaries/import

- 简介：导入字典
- 权限：登录 + API 授权

**请求体为 JSON（`application/json`），不是 multipart 文件上传**：格式与 [`GET /api/v1/dictionaries/:id/export`](#get-apiv1dictionariesidexport) 的响应相同。前端在浏览器端读取用户选择的 `.json` 文件并解析后，把对象作为请求体提交。

导入总是新建字典，创建人记为当前用户；字典类型已存在时拒绝导入，不会合并或覆盖。字典及全部字典项在同一事务中创建，任一校验失败都不会写入任何数据。文件中多余的字段（如 `id`）会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| name | body | string | 是 | 字典名称 | 同新增字典 |
| type | body | string | 是 | 字典类型编码 | 同新增字典，全局唯一 |
| enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| sort | body | integer | 否 | 排序 | 省略为 0 |
| remark | body | string | 否 | 备注 | 最多 255 个字符 |
| details | body | object[] | 否 | 字典项 | 元素不能为 `null`；`value` 在文件内不能重复 |
| details[].label | body | string | 是 | 展示值，首尾空白会被去掉 | 不能为空，最多 64 个字符 |
| details[].value | body | string | 是 | 字典值，首尾空白会被去掉 | 不能为空，最多 64 个字符 |
| details[].extend1 | body | string | 否 | 扩展值 1，首尾空白会被去掉 | 最多 255 个字符 |
| details[].extend2 | body | string | 否 | 扩展值 2，首尾空白会被去掉 | 最多 255 个字符 |
| details[].enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| details[].sort | body | integer | 否 | 排序 | 省略为 0 |

#### 请求示例

```http
POST /api/v1/dictionaries/import
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "性别",
  "type": "gender_v2",
  "enabled": true,
  "sort": 1,
  "remark": "",
  "details": [
    {"label": "男", "value": "1", "extend1": "", "extend2": "", "enabled": true, "sort": 1},
    {"label": "女", "value": "2", "extend1": "", "extend2": "", "enabled": true, "sort": 2}
  ]
}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "导入成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字典文件格式错误 | 请求体不是 JSON 对象（如数组）、字段类型不符，或 `details` 中有 `null` 元素 |
| 400 | 参数错误: 字典类型「gender」已存在 | `type` 与已有字典重复（包括数据范围外的字典） |
| 400 | 参数错误: 字典项「男」：字典值不能为空 | 某个字典项字段校验不通过，`「」` 内为该项去掉首尾空白后的 `label`，冒号后为具体原因，原因同 [字典项管理](./dictionary-detail.md) |
| 400 | 参数错误: 字典值「1」重复 | 文件内两个字典项的 `value`（去掉首尾空白后）相同 |

字典字段的校验错误同 [`POST /api/v1/dictionaries`](#post-apiv1dictionaries)。

### GET /api/v1/dictionaries/options/:type

- 简介：按字典类型获取启用的字典项
- 权限：登录 + API 授权；受数据范围限制

供业务页面按字典类型获取下拉选项（前端请使用 `web/src/utils/dictionary.ts` 中带缓存的 `getDictionary`）。字典被禁用时返回空列表；已禁用的字典项不返回。超出数据范围的字典同样视为不存在。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| type | path | string | 是 | 字典类型编码，精确匹配 | 需 URL 编码 |

#### 请求示例

```http
GET /api/v1/dictionaries/options/gender
Authorization: Bearer <token>
```

#### 响应

直接返回数据，为启用的字典项数组，按 `sort`、`id` 升序，字段同 [`GET /api/v1/dictionaries/:id/details`](#get-apiv1dictionariesiddetails)；字典已禁用或没有启用的字典项时为 `[]`：

```json
[
  {"id": 1, "dictionaryId": 1, "label": "男", "value": "1", "extend1": "", "extend2": "", "enabled": true, "sort": 1}
]
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 404 | 记录不存在: 字典不存在 | 该类型的字典不存在或超出数据范围 |
