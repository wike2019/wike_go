# Wike Admin

Go / Gin / GORM 后端与 Vue 3 / TypeScript 管理端。根目录的 `go.work` 包含 `core`、`server` 两个模块。

## 在线演示

演示站点：[https://demo2.ng2-oa.com/#/login](https://demo2.ng2-oa.com/#/login)

- 演示账号：用户名 `admin`，密码 `admin888`。
- 该账号为只读，不允许修改数据。
- 演示站点按登录失败次数限制 IP：连续输错密码会被限制 1 小时，请按上面的账号登录。

## 启动与升级

- Go 版本以 `go.work` 为准；前端使用 Node.js 22.22.2+ 或 24.15.0+，执行 `npm ci` 安装锁定的依赖。
- 在 `server` 目录运行 `go run .`，使用该目录的 `config.yaml`、SQLite 数据库和 Redis 配置。
- 首次启动自动创建超级管理员 `admin`，必须通过进程环境提供 `WIKE_ADMIN_PASSWORD` 指定初始密码，长度为 12–32 个字符，并包含大写字母、小写字母和数字。未提供或不符合要求时拒绝启动，不再创建固定默认密码。不要把实际密码放入代码、命令历史或配置仓库。初始化后可从运行环境移除此变量。
- 已有超级管理员仍使用旧默认密码时，必须设置上述变量后才能启动；启动会将旧默认密码更新为新密码并使旧会话失效。已有非默认密码的管理员不受影响。已有同名普通 `admin` 账号不会被自动提升为管理员，需先人工确认账号归属。
- 启动时自动迁移 `users.session_version`，密码重置或禁用用户会增加该版本；再次启用不会恢复旧 Token。升级前按常规流程备份 SQLite 数据库。
- 在线用户的登录地点来自离线库 `server/data/ip2region_v4.xdb`（ip2region），可通过 `ip2region_path` 指定其他路径；缺失时仅显示内网 IP，不影响启动。
- 前端在 `web` 目录运行 `npm run dev`，开发代理指向 `http://127.0.0.1:8888`；API 基址使用 `VITE_API_BASE`。

## 第三方组件开关

`server/config.yaml` 中每个第三方组件都有 `enabled` 开关，修改后重启服务生效。设为 `false` 时服务不连接该组件，依赖它的功能和对应的监控页会提示修改配置文件；未写 `enabled` 时视为启用，兼容旧配置。

| 开关 | 关闭后 |
| --- | --- |
| `mysql.enabled` | SQL 导出只能维护模板，预览、导出、识别字段不可用；知识库不可用；MySQL 监控页提示修改配置 |
| `milvus.enabled` | 知识库不可用；Milvus 监控页提示修改配置 |
| `elasticsearch.enabled` | 知识库只走向量召回 |
| `monitor.tdengine.enabled` | 所有监控大盘提示修改配置；告警仍按内存中的采集数据评估 |
| `monitor.postgres.enabled` | PostgreSQL 监控页提示修改配置 |
| `monitor.elasticsearch.enabled` | Elasticsearch 监控页提示修改配置（与知识库用的 `elasticsearch` 相互独立） |

Redis 用于登录会话，不能关闭。`monitor.enabled` 为整个服务器监控的总开关。

## 授权行为

认证成功后，普通账号访问业务 API 必须匹配数据库中已授予角色的 **HTTP 方法 + 路由模板**，如 `PUT /api/v1/users/:id/password`。没有授权返回 HTTP 403；角色的 API 授权变更立即生效。登录和健康检查公开，个人信息、退出登录和菜单树属于登录后的基础接口。

超级管理员负责维护角色、菜单、API 授权、组织结构、系统配置，以及用户的角色和部门分配。普通账号即使获授相关写接口，也不能修改这些授权边界；用户编辑接口不能夹带角色或部门变更，也不能修改超级管理员账号。普通业务操作仍需同时满足 API 权限和数据范围。

新建角色默认只能访问本人数据。已有角色的数据范围保持原值。升级后请由超级管理员核对普通角色的 API 授权，包括页面读取、选项查询等依赖接口；原先只配置菜单、按钮的角色不会自动获得后端 API 权限。

`PUT /api/v1/roles/:id/permissions` 接收 `menuIds`、`buttons` 和可选 `apiIds`，三者在同一事务中保存。`apiIds: []` 清空 API 权限；省略该字段兼容旧版仅保存菜单的调用。

## 请求与凭据保护

- 系统配置接口的操作日志只记录操作人、路径、状态等信息，不记录请求和响应正文；其他 JSON 日志会遮盖密码、Token、API Key、Authorization 和 credential（兼容大小写、下划线及连字符）。读取历史操作日志详情也会应用当前规则。升级前的数据库及备份中可能仍有旧日志凭据，请按日志保留策略清理，并轮换曾记录的模型 API Key。

- 默认请求体上限 1 MiB，可通过 `max_body_bytes` 调整；实际读取受限，包含未提供 Content-Length 的流式请求。超限返回 413。
- 分页默认 `page=1&count=10`，零值兼容默认值；负数、超过 100 的 count 和偏移溢出返回 400。
- 同一 IP 登录失败（用户名或密码错误、账号已禁用）连续 3 次，或 1 小时内累计 5 次，即封禁该 IP 1 小时，期间即使密码正确也返回 429 和 `Retry-After`。登录成功只清零连续失败计数，累计计数保留到 1 小时窗口结束；使用 Redis 原子计数。
- 默认不信任代理转发的客户端 IP。使用反向代理时，通过 `trusted_proxies` 明确配置可信代理地址/CIDR，否则限流按代理地址聚合。
- SMTP 密码留空仅在服务器、端口、加密方式和实际登录账号均未改变时复用。改变其中任何一项需重新输入密码。测试邮件仅超级管理员可发送。
- 异地登录需邮箱验证：密码正确，但该 IP 及其归属地（ip2region）90 天内都没有该账号的成功登录记录时，`POST /api/v1/auth/login` 不返回 token，而是返回 `verify: {ticket, email, expiresIn}`，并向用户邮箱发送含登录地点、IP、设备和 6 位验证码的提醒邮件。凭 `POST /api/v1/auth/login/verify`（`{ticket, code}`）完成登录。验证码 10 分钟有效，只能由发起登录的 IP 使用，同一账号 1 分钟内只发送一次，新验证码使旧验证码失效；验证码错误计入上述 IP 登录失败次数。未配置发件邮箱或用户未填写邮箱时无法验证，按原流程直接登录。

## 视频会议

基于 WebRTC 全连接（mesh），每个房间最多 10 人，支持语音、视频、屏幕共享（同一时间一人）和会内文字聊天。信令走 `GET /api/v1/meeting/ws`，房间保存在服务进程内存中：服务重启后会议全部结束，多实例部署时同一房间的连接必须落在同一实例。无人的房间保留 10 分钟后回收。

- 在菜单管理中新增菜单，组件选择 `views/meeting/index.vue`。普通角色还需授予「视频会议」分组下的 API；其中信令连接凭一次性入会凭证鉴权，是否授权不影响访问。入会链接形如 `/#/meeting?room=123456789`。
- 浏览器只允许在 HTTPS 或 localhost 下使用摄像头、麦克风和屏幕共享。
- 反向代理需转发 WebSocket 升级，如 nginx 的 `proxy_http_version 1.1`、`proxy_set_header Upgrade $http_upgrade`、`proxy_set_header Connection "upgrade"`，并调大 `proxy_read_timeout`。
- 未配置 `meeting.ice_servers` 时只使用公共 STUN，同一局域网或多数家庭网络可直连；跨公网、公司防火墙或对称 NAT 需自建 TURN（如 coturn），配置示例见 `server/config.yaml`。
- mesh 模式下每人要向其余每人各推一路视频，客户端会按人数把摄像头码率降到 300–800 kbps。满 10 人且都开摄像头时，每人上行约 3 Mbps。

## SQL 导出

按 SQL 模板从业务 MySQL（配置项 `mysql`）导出 xlsx。模板保存在核心 SQLite 中，挂载该模块后服务启动时会连接 MySQL，连接失败则拒绝启动。

- 在菜单管理中新增菜单，组件选择 `views/system/sqlExport/index.vue`，按钮配置 `add`、`edit`、`delete`、`export`。普通角色还需授予「SQL导出」分组下的 API：只负责导出的角色授予列表、预览、导出即可，维护模板另需新增、编辑、删除。编辑模板时的字典下拉依赖「获取字典列表」，导出时的字典下拉依赖「按字典类型获取启用的字典项」。
- 参数写作 `{{参数名}}`（字母开头，可含数字和下划线），同名参数可出现多次，只需填写一次。编辑 SQL 时参数配置会自动增删，所有参数导出时必填。参数执行时替换为 `?` 绑定，不会拼接进 SQL，因此不要加引号。
- 参数类型：文本；数字；日期（`YYYY-MM-DD`）；日期时间（`YYYY-MM-DD HH:mm:ss`）；字典下拉（取值需为所选字典中启用的字典项）；多个值（用于 `IN ({{ids}})`，最多 1000 个）。
- 只允许一条以 `SELECT` 或 `WITH` 开头的查询，不能包含 `INTO`、`UPDATE`、`DELETE` 等写操作关键字、直接写的 `?` 和 `/*! */` 注释，并在只读事务（`START TRANSACTION READ ONLY`）中执行。这些检查只是兜底，建议为 `mysql` 配置只读账号，并只授予导出需要的库表。
- 预览、字段识别和导出接口的 HTTP 写入截止时间为查询超时加 2 分钟，用于文件生成及传输；反向代理的读超时也需覆盖该预算（默认可设 `proxy_read_timeout 420s`）。
- `sql_export.timeout`（默认 `5m`）限制单次查询时长；`sql_export.max_rows`（默认 200000，最大 1048575）限制导出行数，超出时报错而不截断。预览最多返回前 50 行。
- 模板可配置「Excel列名」，把查询结果的字段名（忽略大小写，含 `AS` 别名）映射为导出表头，预览同样生效；未配置的字段沿用原字段名，配置了但结果中不存在的字段会被忽略。编辑 SQL 后（输入框失焦或点「从 SQL 识别字段」）会调用「识别SQL的结果字段」接口自动列出字段，列名默认为字段名、已改过的保留。识别时参数中数字绑定 0、其余绑定 NULL，并包一层 `LIMIT 0` 的子查询，不读取数据；查询结果中有重名字段时需用 `AS` 区分。维护模板的角色需授予该接口。
- 超过 15 位的整数和 DECIMAL 以文本写入单元格，避免 Excel 丢失精度。导出请求的操作日志不记录文件内容。

## 邮件发送

「邮件中心」下的写邮件和发送记录页。发件账号固定使用「系统配置 → 发件邮箱」，页面只读显示，未配置时不能发送。

- 菜单：父菜单 `mail`（组件 `views/routerHolder.vue`），子菜单 `mailCompose`（`views/mail/compose/index.vue`，按钮 `send`：发送及发送测试邮件）和 `mailHistory`（`views/mail/history/index.vue`，按钮 `resend`：重新发送）。普通角色还需授予「邮件发送」分组下的 API；选择收件人不需要额外授予用户、部门、角色分组的 API，但只能选到自己数据范围内的用户，手动输入的地址不受此限。
- 正文支持 Markdown 和 HTML。Markdown 在服务端渲染并写入行内样式；HTML 经白名单清理，脚本、事件属性、外部样式表和 `javascript:` 链接会被移除。每封邮件同时附带纯文本部分。预览和发送结果在不允许脚本的 sandbox iframe 中展示。
- 收件人、抄送、密送按顺序去重，密送地址不写入邮件头。每个收件人单独记录结果，部分被拒时其余照常投递。状态「已投递」表示发件服务器已接收，不代表已进入对方收件箱。
- 限制（均可在 `config.yaml` 的 `mail_send` 下覆盖）：`max_recipients`（默认 100）、`max_subject_runes`（200）、`max_content_bytes`（512KB）、`max_attachments`（10）、`max_attachment_bytes`（附件合计 10MB）、`sends_per_minute`（每人每分钟 5 封）、`recipients_per_hour`（每人每小时 500 个收件人）。发送接口的请求体上限为附件合计上限加 2 倍正文上限再加 1MB（默认约 12MB），反向代理需放宽 `client_max_body_size`。
- 发送记录：普通用户只能看到自己的记录，超级管理员可看全部并按发送人筛选。支持重新发送（可只重发失败的收件人）和复制为新邮件（附件一并复制）。附件以二进制保存在 `core.db` 中，目前没有删除记录的功能。
- 草稿只属于创建人，每人最多 50 份，不保存附件。邮件接口的操作日志不记录正文，预览接口不记录日志。服务重启时，未发送完的邮件标记为失败。

## 大模型聊天

AI 模块下的对话页，交互类似 DeepSeek Chat：左侧按时间分组的历史对话，中间流式显示回复。思考模型（如 `deepseek-reasoner`）返回的思考过程会折叠显示。模型使用「系统配置」里的查询模型，接口需兼容 OpenAI 的 `/chat/completions`。

- 父菜单组件选择 `views/routerHolder.vue`，名称填 AI。子菜单名称填「大模型聊天」，组件选择 `views/ai/chat/index.vue`。
- 普通角色还需授予「大模型聊天」分组下的 API。未配置查询模型时页面会提示，不能发送消息。
- 重新生成期间保留旧答案和提问设置；参数校验失败、模型失败、流提前结束或用户停止时保留旧答案，完整生成后才事务替换。首次生成中断时仍保存已收到的部分内容。
- 对话只属于创建它的用户。单次提问最长 16000 个字符，单次回复最长等待见 `ai_chat.timeout`（默认 5 分钟）。
- 输入框旁的「联网搜索」打开后，会先用必应检索网页，再把结果交给模型，并在回复上方显示来源。检索失败时仍会回答，并说明这次没有查到网页。重新生成沿用当前开关。
- 反向代理需要关闭响应缓冲并放宽读超时，否则回复会在中途断开。nginx 示例：`proxy_buffering off;`、`proxy_read_timeout 300s;`。接口已发送 `X-Accel-Buffering: no`。
- 输入框旁可选择一个知识库，并按标签、分类、适用版本过滤，与联网搜索二选一。选择后先检索知识库，回复上方列出引用的切片（含章节、版本、相关度），模型引用的知识库图片会直接显示。知识库设为严格模式时，没有检索到足够相关的资料就直接回复「没有找到」，不调用模型；宽松模式下会让模型说明资料不足后再按常识回答。

## 知识库

AI 模块下的「知识库」页，用于 RAG 问答：上传 Markdown 文档，预览切片后入库，在「命中测试」里调试检索效果，在大模型聊天中选择知识库提问。

**依赖与配置**（示例见 `server/config.yaml`）：

- 顶层 `milvus`：向量库，必需；未启用（`milvus.enabled: false`）或未配置 `address` 时知识库接口返回不可用。每种向量维度一个集合，名为 `{knowledge.collection_prefix}_d{维度}`。
- 顶层 `elasticsearch`：BM25 全文检索，需安装 IK 分词插件（analysis-ik），首次写入或检索时自动创建索引 `{knowledge.es_index}_v1` 和同名别名。未启用或未配置时只走向量召回。
- `knowledge`：文件存储目录 `storage_dir`（原始 md 与图片，需持久化并纳入备份）、图片链接签名 `image_secret`/`image_url_ttl`、上传与解压上限、嵌入批量、图片识别并发、后台任务并发、每篇文档保留的历史版本数等。上传接口的请求体上限单独按 `max_zip_bytes` 放宽，反向代理的 `client_max_body_size` 需同步调大。
- 文档、版本、切片、任务表在业务 MySQL（`mysql`）中，启动时自动迁移。
- 「系统配置 → AI 配置」中：嵌入模型必需；图片识别模型（如 `qwen-vl-max`）和重排序模型（如 `qwen3-rerank`）可选，都可以用与嵌入模型相同的百炼 API Key 和兼容模式地址，地址为百炼域名时重排序会自动改走原生 rerank 接口。各模型都有「测试连接」。

**菜单与权限**：

- 在 AI 菜单下新增子菜单「知识库」，组件选择 `views/ai/knowledge/index.vue`，按钮配置 `add`（新建知识库、上传文档）、`edit`（修改设置、元数据、启停、新版本）、`delete`。
- 普通角色需授予「知识库」分组下的 API；只用于问答的角色授予「大模型聊天」分组里的「获取可用于问答的知识库」「获取知识库的元数据筛选项」即可。图片接口凭签名链接免登录访问，签名绑定用户和有效期。
- 知识库只有创建人和超级管理员可管理；可见范围设为「公开」后，所有登录用户可在问答和命中测试中使用。

**文档与版本**：

- 只接受 `.md`（≤10MB），或包含多个 md 和其引用图片的 `.zip`（≤100MB）。md 中的相对路径图片必须随 zip 上传；网络图片和 `data:` 图片会下载后保存，禁止访问内网地址。小于 64px 或 1KB 的图片（图标、分隔线）会被跳过。
- 上传后在后台解析，可预览每篇文档的切片与原文（点击切片高亮原文位置）、图片识别结果，修改元数据、调整切片参数重新切片、修改图片描述，确认后才入库。未确认的草稿 24 小时后自动清理。
- 同一知识库内文件名重复的上传会被拒绝，需在文档上点「新版本」；内容与已有文档完全相同也会被拒绝。
- 更新文档时先为新版本建好索引，成功后才切换为生效版本并清理旧版本索引，建索引期间和失败时旧版本照常可检索。检索结果会回查 MySQL，只保留生效版本，不会查到旧版本。
- 元数据来自 md 的 front matter：`title`、`author`、`tags`、`category`、`summary`，来源链接 `source`（或 `source_url`、`url`），适用版本 `version`（或 `applies_to`），生效日期 `date`（或 `effective_date`），其余字段作为自定义字段。可在预览和文档详情中修改，修改会生成新版本；新版本未写的字段沿用上一版本。元数据用于列表展示、检索过滤、全文检索加权（标题、标签）和提示词。
- 知识库首次建索引时绑定当前的嵌入模型和维度，之后更换嵌入模型会拒绝建索引和检索，需恢复配置或新建知识库重新上传。

**检索**：向量与全文两路召回（带元数据过滤），回查生效版本，RRF 融合后重排序，再依次过滤：向量相似度低于 `vectorMinScore`、重排序分数低于 `rerankMinScore`、低于最高分的 `relativeRatio` 倍。未启用重排序模型时按向量相似度 `fallbackMinScore` 过滤。`rerankMinScore` 默认 0.35 适用于 `qwen3-rerank`，`gte-rerank-v2` 分数整体偏低，建议 0.1 左右，请用命中测试查看被过滤的候选和原因后调整。某一路不可用时自动降级，并在命中测试和聊天中提示。

连接实际服务的端到端测试（使用 `server/config.yaml` 和 `server/db/core.db` 中的 AI 配置，临时集合与索引名为 `wike_kb_smoke`，结束后删除）：

```sh
cd server
KB_LIVE=1 KB_LIVE_RERANK=qwen3-rerank go test ./knowledge -run LiveBackends -v
KB_LIVE_VISION=qwen-vl-max go test ./knowledge -run LiveVision -v
```

## PostgreSQL 监控

大盘监控下的「PostgreSQL 监控」页，与 MySQL 监控一样按 `monitor.interval` 采集，写入 TDengine 超级表 `postgres_stats`，并可在告警中心配置阈值告警。配置项为 `monitor.postgres`（`host`、`port`、`user`、`password`、`database`、`sslmode`），示例见 `server/config.yaml`；`monitor.postgres.enabled` 为 `false` 或未配置 `host` 时不监控。

- 菜单组件选择 `views/dashboard/postgres/index.vue`。
- 只查询 `pg_stat_activity`、`pg_stat_database`、`pg_locks` 等统计视图，占用一个连接，`application_name` 为 `wike_monitor`。建议使用只读账号并授予 `pg_monitor` 角色（`GRANT pg_monitor TO 账号;`），否则看不到其他用户会话的状态。
- 事务、行读写、缓存命中率等速率是全部库的合计，数据库大小只统计所连的库。复制延迟只在备库上有值，为最后一次回放距今的时长，主库空闲时也会增长。
- 升级后首次启动会补建三条默认告警：不可用、连接使用率超过 80%、存在超过 10 分钟的事务。删除后不会重建。
- 连接实际库的集成测试：`WIKE_POSTGRES_DSN='postgres://用户:密码@主机:5432/库?sslmode=disable' go test ./server/monitor -run PostgresProbeIntegration`。

## Milvus 监控

大盘监控下的「Milvus 监控」页，按 `monitor.interval` 采集，写入 TDengine 超级表 `milvus_stats`，并可在告警中心配置阈值告警。连接信息和开关取自顶层 `milvus`（`enabled`、`address`、`username`、`password`、`database`），未启用或未配置 `address` 时不监控；`monitor.milvus.metrics_address` 为指标端口，示例见 `server/config.yaml`。

- 菜单组件选择 `views/dashboard/milvus/index.vue`。
- 可用性、延迟、库和集合通过 19530 端口的 REST v2 接口获取，开启认证时用 `root` 等账号的 `Bearer 用户名:密码` 访问；每轮对前 100 个集合各查询一次行数和加载状态。行数只含已 flush 的数据，与 Milvus 的 `get_stats` 一致。
- 搜索、查询、写入 QPS，平均延迟，向量吞吐，网络，CPU 和内存来自 9091 端口的 `/metrics`，该端口不需要认证。端口不通时页面顶部提示原因，其他指标照常采集，不算作不可用。集群部署时 `/metrics` 只反映所填节点，应填 Proxy 节点。
- 升级后首次启动会补建两条默认告警：不可用、平均搜索延迟超过 1 秒持续 5 分钟。删除后不会重建。
- 连接实际实例的集成测试：`WIKE_MILVUS_ADDRESS=主机:19530 WIKE_MILVUS_USERNAME=root WIKE_MILVUS_PASSWORD=Milvus go test ./server/monitor -run MilvusProbeIntegration`。

## Elasticsearch 监控

大盘监控下的「Elasticsearch 监控」页，按 `monitor.interval` 采集，写入 TDengine 超级表 `es_stats`，并可在告警中心配置阈值告警。配置项为 `monitor.elasticsearch`（`enabled`、`address`、`username`、`password`、`api_key`、`insecure_skip_verify`），示例见 `server/config.yaml`；未启用或未配置 `address` 时不监控。兼容 OpenSearch。

- 菜单组件选择 `views/dashboard/elasticsearch/index.vue`。
- 每轮调用 `/`、`/_cluster/health`、`/_cluster/stats`、`/_nodes/stats`、`/_cat/indices` 五个只读接口。以集群健康接口能否访问判断可用性，集群为红色时仍算可用；其余接口失败时页面顶部提示原因，对应指标暂缺。开启安全认证时账号需有 `monitor` 集群权限和全部索引（`*`）的 `monitor` 权限，填写 `api_key` 时忽略账号密码。
- 集群状态记为数值：0 绿色、1 黄色、2 红色。堆内存用量为全部节点之和，堆内存使用率、CPU 和磁盘使用率取最高的节点。
- 写入、查询速率和平均耗时来自各节点的 `index_total`、`query_total` 等计数器，按分片统计：一次写入会在主分片和每个副本上各计一次，一次搜索会在命中的每个分片上各计一次。节点重启的那一轮不计入该节点。
- 索引列表按存储大小排序，最多 100 个，不含隐藏索引和系统索引；索引数量、文档总数和存储大小来自集群统计，包含这些索引。
- 升级后首次启动会补建四条默认告警：不可用、集群状态为红色、堆内存使用率超过 90% 持续 5 分钟、磁盘使用率超过 85%（ES 的低水位）持续 5 分钟。删除后不会重建。
- 连接实际实例的集成测试：`WIKE_ES_ADDRESS=主机:9200 WIKE_ES_USERNAME=elastic WIKE_ES_PASSWORD=密码 go test ./server/monitor -run ESProbeIntegration`。

## 工作流

「工作流」菜单下的审批模块：用可视化设计器画流程、配置表单，员工发起申请，审批人在「待我审批」中处理。

- 菜单：首次启动（已有超级管理员时）自动写入父菜单 `workflow` 和六个子菜单：`wfStart` 发起申请、`wfTodo` 待我审批（按钮 `batchApprove` 批量通过，菜单上显示待办数）、`wfMine` 我的申请、`wfDone` 我已审批、`wfDesign` 流程设计（按钮 `add`、`edit`、`publish`、`delete`）、`wfMonitor` 流程监控（按钮 `cancel` 强制作废、`retry` 异常重试）。只写入一次，删除后不会重建。
- 接口分三组：「工作流」（发起、审批、撤回等，所有使用审批的角色都要授予）、「流程设计」、「流程监控」。普通角色按需授予菜单和对应分组的 API。流程监控只能看到自己数据范围内的申请。
- 设计器：节点有开始、审批、HTTP、脚本、成功、失败，逻辑控制有决策、并行、合并。支持复制/剪切/粘贴、撤销/重做、全选、删除、导出 SVG/PNG/JPG、缩放和适应画布，快捷键见右侧面板。审批节点里勾选「可退回到」后，图上会出现红色虚线「驳回至：节点」。保存草稿不校验，发布时校验，问题节点标红。已发布的版本不可修改，再次发布生成新版本，进行中的申请继续按原版本流转。
- 审批节点：审批人可以是指定用户、角色、发起人的部门负责人（可逐级向上）、发起人本人或发起时自选；多人时支持或签、会签、依次审批。操作包括同意、驳回（结束流程）、退回到指定节点或发起人、转交、加签；可设审批时限和超时动作。找不到审批人时转交超级管理员或自动通过。发起人在第一个审批人处理前可撤回，流程结束前可作废；驳回、退回时必须填写意见，意见和撤回原因不超过 500 个字符。
- 条件：连线条件和脚本使用 [expr](https://expr-lang.org/) 表达式，可用表单字段标识及 `initiator.id`、`initiator.deptId`、`initiator.name`、`initiator.dept`（部门名称）。决策节点按顺序匹配，都不满足时走默认分支。
- HTTP 节点由服务器发起请求，仅超级管理员可以添加或修改。默认拦截内网、本机和保留地址，确需访问时在 `config.yaml` 中配置 `workflow.http_allow_hosts`（主机名列表）。
- 示例流程：请假（超过 3 天需总经理审批）、报销（按金额分支）、采购（脚本计算总价，财务与行政并行审核后合并）、用印（部门负责人或签）和通用审批（发起时自选审批人，依次审批）。系统中存在「人事」「财务」角色时按角色审批，否则由第一个超级管理员审批；部门未设置负责人时由超级管理员兜底，可在「部门管理」中设置负责人。
- 错误语义：业务校验失败返回 400，无权查看或处理返回 403，申请不存在返回 404，内部错误返回 500 且不暴露细节。转交、加签选人时的用户列表按当前用户的数据范围过滤。详细接口见 `docs/api/workflow*.md`。

## 演示模式

`server/config.yaml` 中设置 `demo: true` 并重启后生效，未写时视为关闭。

- 除登录、登录验证和退出登录外，所有 GET、HEAD、OPTIONS 以外的请求一律返回 403 和「demo不允许修改」，超级管理员也一样；前端会直接弹出这条提示。会话失效仍先返回 401，被拒绝的请求不写操作日志。创建会议、大模型聊天、各类预览等 POST 接口同样被拒绝。
- 首次启动时写入一次演示数据：7 个部门、4 个角色、12 个用户（含 1 个禁用账号）、4 个字典，以及最近 14 天的 80 条登录日志和 80 条操作日志。`settings` 中的 `demo_seeded` 标记保证重启不会重复写入，删除演示数据后也不会重建。部门总是新增；同名的用户、角色、字典已存在时沿用或跳过，不会被修改。
- 演示用户的密码是随机哈希，没有人知道明文，不能登录，也不会创建超级管理员。
- 超级管理员 `admin` 的演示密码固定为 `admin888`（不满足正式环境的初始化密码策略，仅 demo 模式生效）：未设置 `WIKE_ADMIN_PASSWORD` 时，每次启动都会检查，密码不是 `admin888` 就重置并使旧会话失效，已经是则不动，重启不会踢掉已登录的人。显式设置了 `WIKE_ADMIN_PASSWORD` 时仍按原有规则处理，不会被重置。前端登录页在 `VITE_DEMO=true` 的构建下显示并预填该账号密码。
- 演示数据只写入 `core.db` 的 SQLite，不会触碰业务 MySQL。

## 打包部署

`deploy/build.sh` 构建前端、将 `web/dist` 嵌入 Go 程序，并交叉编译 Linux（CentOS 可用）和 Windows 的 amd64 包。程序会自己提供前端页面，无需另配 nginx。

```sh
deploy/build.sh                          # linux + windows，输出到 release/
deploy/build.sh -t linux                 # 只打 linux；可选 linux、windows、darwin、all，逗号分隔
deploy/build.sh --skip-web -o /tmp/out   # 复用现有 web/dist，指定输出目录
deploy/build.sh --no-logs --no-knowledge # 不拷贝现有日志和知识库文件
```

- 每个平台生成 `release/wike-<平台>-amd64/` 目录和同名 `.tar.gz`（linux）或 `.zip`（windows）。目录内含程序 `wike-server`（Windows 为 `wike-server.exe`）、`config.yaml`、`db/core.db`、`data/`（ip2region、知识库）、`logs/`，以及 `start.sh`/`stop.sh`（linux，`./start.sh -d` 后台运行）或 `start.bat`（windows），另附 `wike.service.example` systemd 示例。
- 数据库用 `sqlite3 .backup` 在线备份，开发服务运行中也能得到一致的副本；没有 `sqlite3` 时直接复制文件。
- 程序旁有 `config.yaml` 时以程序所在目录为工作目录，从其他目录启动或双击运行也能找到配置、数据库和日志；设 `WIKE_KEEP_WORKDIR=1` 可关闭。`go run` 不受影响。`wike-server --version` 输出版本和构建时间。
- 前端请求（`/api` 以外的 GET、HEAD）不经过鉴权等全局中间件；`assets/` 下带哈希的文件长期缓存，`index.html` 每次校验。开发环境 `server/static/dist` 只有占位文件，服务不提供前端页面，继续使用 `npm run dev`。
- 所有依赖均为纯 Go（SQLite 使用 `glebarez/sqlite`，TDengine 使用 WebSocket 驱动），以 `CGO_ENABLED=0` 静态编译，不依赖 CentOS 的 glibc 版本。
- 产物中的 `config.yaml`、`db/core.db` 是真实配置和数据，含密钥和密码，不要公开分发。`release/` 自带 `.gitignore`，不会进入版本库。目标机器须能访问配置中的 Redis、MySQL、TDengine 等地址，并在防火墙放行 `port`。

## 接口文档

全部接口的文档在 `docs/api`：`README.md` 为总览（认证、响应格式、错误码、分页、上传下载与 SSE 约定）和分组索引，每个 API 分组一个文件。新增、修改或删除接口时须在同一次改动中更新文档，模板见 `docs/api/README.md`「文档规范」；新挂载的控制器还需登记到 `server/controller/apidoc_test.go` 的 `apiDocControllers`。

`server` 目录下运行 `go test ./controller -run TestApiDoc`，会比对注册的路由与文档，列出未写文档、已失效或简介不一致的接口。前端静态文件等非 `/api` 路由以及内核直接注册的 `/api/v1/health`、`/api/v1/token` 不在校验范围内。

## 验证

```sh
go test ./server/... ./core/...
```

在 `web` 目录执行：

```sh
npm test
npm run build
```

后端测试使用临时 SQLite、Redis 和 SMTP 模拟服务，需要本机监听端口权限。前端 Vitest 测试覆盖权限初始化、会话切换、旧请求拒绝、失败重试及权限保存，组件测试使用 jsdom。
