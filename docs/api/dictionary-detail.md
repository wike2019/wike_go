# 字典项管理

路径前缀 `/api/v1/dictionary-details`，代码见 `server/controller/dictionary.go` 的 `DictionaryDetailController`，前端调用见 `web/src/api/dictionary.ts`，类型见 `web/src/types/dictionary.ts`。字典项的查询见 [字典管理](./dictionary.md) 的 `GET /api/v1/dictionaries/:id/details` 和 `GET /api/v1/dictionaries/options/:type`。

数据范围：字典项跟随所属字典的数据范围（按字典创建人所在部门归属，见 [字典管理](./dictionary.md)）。所属字典超出当前用户数据范围时，字典视为不存在（新增时）或字典项视为不存在（编辑、删除时）。

字典项字段校验（`checkDetailFields`，各字段先去掉首尾空白，按顺序返回首个不满足的原因）：

| 字段 | 约束 | 错误原因 |
| --- | --- | --- |
| label | 不能为空，最多 64 个字符 | 展示值不能为空 / 展示值不能超过64个字符 |
| value | 不能为空，最多 64 个字符，同一字典内唯一 | 字典值不能为空 / 字典值不能超过64个字符 / 字典值「x」已存在 |
| extend1、extend2 | 各最多 255 个字符 | 扩展值不能超过255个字符 |

### POST /api/v1/dictionary-details

- 简介：新增字典项
- 权限：登录 + API 授权；受数据范围限制（所属字典需在数据范围内）

先校验所属字典是否存在，再校验字段。请求体中的 `id` 会被忽略。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| dictionaryId | body | integer | 是 | 所属字典ID | 字典需存在且在数据范围内 |
| label | body | string | 是 | 展示值，首尾空白会被去掉 | 最多 64 个字符 |
| value | body | string | 是 | 字典值，首尾空白会被去掉 | 最多 64 个字符，同一字典内唯一 |
| extend1 | body | string | 否 | 扩展值 1，含义由使用方约定 | 最多 255 个字符 |
| extend2 | body | string | 否 | 扩展值 2，含义由使用方约定 | 最多 255 个字符 |
| enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| sort | body | integer | 否 | 排序，升序 | 省略为 0 |

#### 请求示例

```http
POST /api/v1/dictionary-details
Authorization: Bearer <token>
Content-Type: application/json

{"dictionaryId": 1, "label": "男", "value": "1", "extend1": "#409eff", "extend2": "", "enabled": true, "sort": 1}
```

#### 响应

操作提示，不返回新字典项的 ID：

```json
{"code": 200, "msg": "新增成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 404 | 记录不存在: 字典不存在 | `dictionaryId` 缺失、为 0、不存在或超出数据范围 |
| 400 | 参数错误: 展示值不能为空 | `label` 为空 |
| 400 | 参数错误: 展示值不能超过64个字符 | `label` 超长 |
| 400 | 参数错误: 字典值不能为空 | `value` 为空 |
| 400 | 参数错误: 字典值不能超过64个字符 | `value` 超长 |
| 400 | 参数错误: 扩展值不能超过255个字符 | `extend1` 或 `extend2` 超长 |
| 400 | 参数错误: 字典值「1」已存在 | 同一字典内已有相同 `value` |

### PUT /api/v1/dictionary-details/:id

- 简介：编辑字典项
- 权限：登录 + API 授权；受数据范围限制（所属字典需在数据范围内）

全量覆盖字典项字段，省略的字段按零值保存（如省略 `enabled` 即禁用）。不允许把字典项移动到其他字典：请求体中的 `dictionaryId` 会被忽略，始终保留原所属字典。

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典项ID | > 0 |
| label | body | string | 是 | 展示值 | 最多 64 个字符 |
| value | body | string | 是 | 字典值 | 最多 64 个字符，同一字典内与其他项不重复 |
| extend1 | body | string | 否 | 扩展值 1 | 最多 255 个字符 |
| extend2 | body | string | 否 | 扩展值 2 | 最多 255 个字符 |
| enabled | body | boolean | 否 | 是否启用 | 省略为 `false` |
| sort | body | integer | 否 | 排序 | 省略为 0 |

#### 请求示例

```http
PUT /api/v1/dictionary-details/1
Authorization: Bearer <token>
Content-Type: application/json

{"label": "男性", "value": "1", "extend1": "#409eff", "extend2": "", "enabled": true, "sort": 1}
```

#### 响应

操作提示：

```json
{"code": 200, "msg": "编辑成功", "traceId": ""}
```

#### 错误

| code | msg | 场景 |
| --- | --- | --- |
| 400 | 参数错误: 字典项ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典项不存在 | 字典项不存在，或所属字典超出数据范围 |
| 400 | 参数错误: 请求体格式错误 | 请求体不是合法 JSON，或字段类型不符 |
| 400 | 参数错误: 字典值「1」已存在 | 同一字典内其他字典项已使用该 `value` |

字段校验错误同 [`POST /api/v1/dictionary-details`](#post-apiv1dictionary-details)。

### DELETE /api/v1/dictionary-details/:id

- 简介：删除字典项
- 权限：登录 + API 授权；受数据范围限制（所属字典需在数据范围内）

#### 请求参数

| 参数 | 位置 | 类型 | 必填 | 说明 | 约束 |
| --- | --- | --- | --- | --- | --- |
| id | path | integer | 是 | 字典项ID | > 0 |

#### 请求示例

```http
DELETE /api/v1/dictionary-details/1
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
| 400 | 参数错误: 字典项ID无效 | `id` 不是正整数 |
| 404 | 记录不存在: 字典项不存在 | 字典项不存在、已删除，或所属字典超出数据范围 |
