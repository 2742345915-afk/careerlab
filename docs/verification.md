# 实际验证记录

记录日期2026-11-15（Asia/Shanghai）。此页保留各轮验证所属版本；以下服务集成使用真实MySQL/Redis。最新个人Key（BYOK）版本的Go、HTTP、契约和5分钟负载计数已汇总。未将缺环境的skip、provider fixture或HTTP连通解释为真实模型质量、浏览器或隔离判题验收。

本轮增量：受控邀请注册已接入。设置 `REGISTRATION_INVITE_CODE` 或逗号分隔的 `REGISTRATION_INVITE_CODES` 轮换集后，注册必须提交匹配邀请码；`GET /api/v1/auth/options` 暴露能力标志，Web 注册页按标志显示输入框。缺失、错误、单值和轮换集邀请码的 HTTP 测试均通过。邀请码不写入日志、源码包或用户资料。

二期桌面第一阶段：`apps/desktop` 的 Electron Main/Preload 和 `packages/desktop-bridge` 已加入 workspace；桌面构建会先构建 `web-workspace`、`web-interview`、`web-shell`，复制两个 Federation Remote 到本地 Renderer，再编译 Main/Preload。运行时启用 `contextIsolation`、sandbox、关闭 `nodeIntegration`，并限制导航、外链、文件大小和 IPC 输入。桌面运行时配置会注入 API baseURL；`remote-manifest.json` 在启动前校验版本、文件大小与 SHA-256，篡改测试通过；`pnpm typecheck`、`pnpm build` 和桌面运行时单元测试通过。尚未将安装器、签名、自动更新和真实桌面交互宣称为完成。

Windows 便携交付：官方 Electron 39.2.0 win32-x64 运行时已下载并解压至 `apps/desktop/release/CareerLab-win32-x64/`，入口为 `CareerLab.exe`；同目录生成 `CareerLab-win32-x64-portable.zip`。`resources/app/package.json`、`dist/main.js`、`dist/preload.js`、`renderer/remote-manifest.json`、`renderer/remotes/workspace/remoteEntry.js` 和 `renderer/remotes/interview/remoteEntry.js` 均存在。便携 EXE SHA-256 为 `abab2a4670af9ac32e42e5c8a496e83a38a2dc5d0db0664380041797dac3e93d`，最新 ZIP SHA-256 为 `f58dcc7ae68e56c9fd49df457e6bda1641392f23085f1d95c012710321950246`。无显示会话下启动进程不会自动退出，未将其解释为浏览器/桌面交互通过。

| 检查 | 实际结果与适用范围 |
|---|---|
| Node/TS | 最新 `pnpm test` 41项全部通过，其中新增桌面 Renderer manifest 完整性测试；覆盖SSE/用户Key隔离及备份目标、manifest、SHA-256、dry-run、篡改拒绝与保留清理。`pnpm typecheck`与`pnpm build`均通过；测试使用显式本地provider，无真实Key或外部调用。 |
| Go工程 | 最新扩展全仓串行验收 `go-test-v1-final-full-20261115.jsonl` 在隔离 MySQL（127.0.0.1:3311，独立业务测试 schema及独立轮换 schema）、认证 Redis DB14、专用 RabbitMQ `careerlab_test` vhost上执行，150个实际测试150通过、0跳过、0失败；另9个无测试文件包级 `skip` 不计作测试用例。记录由 `go test -json ./... -p 1 -count=1` 生成，迁移在测试启动时执行。更早 clean baseline、复用 schema 污染失败和题池专用失败记录均保留用于追溯。`go vet ./...`、前端类型/构建与契约门禁通过。此前127/143项结果属于历史轮次。 |

验收环境说明：在最终 clean 复跑前，曾复用已有测试 schema 执行 `go-test-final-recheck-20261115.jsonl`；该记录已保留，汇总显示143个用例中141通过、1失败、1跳过。失败发生在知识清理租约断言，原始日志明确为 `expired cleanup lease should be reclaimed by exactly one worker; claimed=3`，原因是复用 schema 中遗留的3条 `READY` cleanup job 污染了租约竞争前置状态。该轮次不计入最终基线，也没有覆盖或删除失败证据；随后使用全新隔离 schema（主测试库 `careerlab_recheck2_20261115_test`，密钥轮换库独立 schema）重跑，clean JSONL/summary 记录143/143通过、0跳过、0失败。
| 在线账号恢复 | 重启后的正式本机服务通过真实HTTP回归：临时账号注册201、恢复码签发200、密码重置200、旧会话401、旧密码401、新密码登录200、恢复码复用400，随后账号删除200。恢复码明文未写入报告，测试账号已清理。 |
| Go HTTP | 原始前版本Go HTTP10组通过，独立API进程、careerlab_test/Redis15，覆盖账号/会话、资料/岗位版本与引用、计划确认、run/回答幂等、撤权、代码快照/选attempt、待办、删源/面试/账号、他人保留与重启，无真实模型/Judge。 |
| Go+BFF HTTP | BYOK Go+BFF HTTP13组通过，13次显式本地provider fixture调用、8角色：Resume/JD/Plan/Question/Review/CLARIFY/Training/Intent，子进程均停止；覆盖授权/确认/重放/引用/取消/模式限制、私有原件存取删除和本地fixture协议SSE草稿→Go提交→citation/done。个人Key隔离、轮换、删除和无全局Key回退均在这组验收中覆盖；不代表真实供应商兼容性或语义质量。 |
| BYOK实现与前端 | 已实现每用户Settings配置OpenAI/DeepSeek/阿里云百炼及模型/个人Key，GET只回状态与末4位提示；每次保存重输非空Key，password输入保存/删除后清空、不写浏览器本地存储。MySQL AES-256-GCM密文绑定账号/服务商/版本，无全局Key fallback；每次模型attempt及调用后复核版本；删Key/删号清密文与nonce并留版本墓碑。Node守卫fixture及Go/BFF BYOK HTTP已过；设置页、未配置禁AI而手工仍可用及无Key保存后取消自动生成，目前只静态/type/build检查，无浏览器验收。 |
| MySQL一致性 | 实测事务回滚、唯一约束、双API可见/取消、按版本与冻结hash裁决、报告多版本与精确评分、源/Memory/面试/账号原子删除及晚写屏障。 |
| 私有FileStore与备份恢复 | 真实MySQL原始字节与元数据分离保存，实测本人存取/他人不可见、requestId及内容不可变重放、容量限制、仅删原件保留文本、墓碑防复活；源/账号删除同事务清理BLOB及元数据。BFF实测安全下载响应头，原件不作为模型分析输入；无对象存储适配器/断点上传/OCR。恢复工具5项脚本测试通过；隔离MySQL备份、dry-run、apply演练通过，源库与恢复库47张表名及行数匹配，额外探针表3行也一致。证据见`live-backup-restore-acceptance.json`。这只证明隔离实例演练，不证明生产恢复权限、撤回墓碑回放或灾难恢复就绪。 |
| Agent检索依赖 | 实测PLAN/QUESTION/TRAINING/REVIEW授权公共证据的用途与可派生限制、冻结版本/hash、送模前及提交复核、撤权后拒绝旧提交与遮蔽派生内容；模型只获有界公开证据投影，公共知识不能证明候选人经历。生产 `SearchTx` 对MySQL FULLTEXT/ngram、受限LIKE和本地稀疏词项向量候选做RRF，并返回独立分数/命中策略；新增真实MySQL断言覆盖三来源排名元数据及撤权排除。Resume分析不引入公共检索。稀疏向量编码中文字符n-gram与标识符，不是神经Embedding；语义召回质量基线、关键词/向量收益对比仍未验。 |
| 意图与增量流 | 本地HTTP provider fixture验证只传当前文本、明确枚举/完整命令优先、低置信及FINISH先确认、未配模型明确失败；分类本身不写业务。fixture协议SSE在完成前产生顶层题干delta，跨Unicode/转义正确、其他字段不预览；正式question/citation/done须待Go提交。前端标草稿、失败保留输入及停止/切换清理已检查源码，尚无浏览器验收。 |
| 精确评分 | math/big.Rat公式/固定维度/题组权重、缺组不归一、选attempt冻结；69及46.50→47等确定性回归。使用结构化fixture评价，不证明真实能力评分有效。 |
| Redis | 真实认证PING；100请求配额只7获准；100账号模型lease竞争仅1获准，错误token不能释放、正确释放/TTL有实测。BFF生成入口不再维护进程内activeRuns，跨实例重复请求统一由Go/Redis token绑定lease返回`RUN_IN_PROGRESS`，被拒请求不会把已有RUN写成失败；普通认证受控fallback、昂贵操作故障关闭。 |
| 共练 | 真实MySQL100请求抢末席：1确认99候补；取消按序递补、截止重开、出席、私人反馈/共享/撤回与Memory生命周期实测。 |
| 共练扩容 | 已报名场次扩容必须显式确认；截止前按服务端 FIFO 递补，并在同一事务写入递补/变更通知；缩容拒绝，截止后须走独立重新开放操作。PDF未定义私有场次邀请名单协议，当前可见范围为组织者和已有报名者。真实隔离MySQL生命周期断言需以对应JSONL为准。 |
| RabbitMQ | 官方OTP/Rabbit ZIP SHA256核验、便携普通隐藏进程；5672/25672/4369仅loopback，无15672管理网页。独立careerlab_test vhost实际Outbox发布确认→消费→Inbox+1通知；重复delivery仍仅1有效通知。账号屏障加入后复测通过。 |
| 后台 | 真实MySQL来源/逐行导入/审核/批准/索引/撤回/旧事件拒绝/失败重试/清理；清理失败保留非敏感错误码并在列表展示，权限校验后可重试，成功清除旧码；耗尽第3次lease后的BUILDING恢复为FAILED并可人工重试。模板/Rubric/原创题协议实际发布冻结；模型metadata幂等/未知null/无正文；删号公共许可保留与私人草稿清理实测。 |
| 备份保留与清理 | `prune-backups.mjs` 默认仅预览30天前且 manifest/大小/SHA-256 可验证的备份对，显式 `--apply` 才删除；损坏或不完整备份保留并报告。6项保留期脚本测试通过，另有5项备份恢复脚本测试通过；未执行真实备份删除，也未配置周期调度、加密或离机复制。 |
| PDF | 使用明确生成的单页文本PDF和空白PDF，真实父进程→独立child：提取32字符/1页→拒绝扫描空白→重复文本成功；child正常exit。10MiB/50页/50000字、2并发、15s/128MiB V8堆约束；没有OCR或完整恶意PDF安全认证。 |
| Judge工程 | 协议HTTP fixture测试与真实Redis持久token/重启不重复submit/不确定提交SYSTEM_ERROR通过；vet/build通过。未启动真实Judge0、未运行候选代码，未验证禁网/资源/逃逸/Go编译隔离，不能称安全执行通过。 |
| Judge隔离预检 | `scripts/judge-isolation-preflight.mjs` 的 Compose/配置与协议静态预检16/16通过，覆盖镜像摘要、内部网络、loopback暴露、无业务目录挂载、禁网、资源上限、样例密钥占位符、gateway测试和 `go vet`。本机 Docker daemon 不可用，整体结果为 `blocked_external`，没有启动 Judge0 或执行候选代码。证据见 `judge-isolation-preflight.json`。 |
| 早期5分钟模拟负载 | 形成于FileStore、意图、Agent检索和增量流接入前。专用careerlab_load_test+Redis14，20客户端至少循环5分钟（含收尾308.641秒），580次结构化生成成功、peak provider=20/remaining=0、子进程已停；普通HTTP2340次、P95=186ms/P99=264ms，生成P95=10499ms/P99=10676ms，provider固定10秒。此结果仅为该前版本基线。 |
| 增量流接入后/BYOK前负载 | 专用*_load_test与隔离Redis，20客户端、315.184秒（含清理），450次模拟生成与provider调用成功、peak=20/remaining=0、无失败、子进程均停止。普通HTTP1820次、P95=1042ms/P99=1313ms，生成P95=14076ms/P99=17775ms；provider固定10秒。仅为BYOK接入前版本基线，不代表真实供应商流延迟/质量或最新BYOK容量。 |
| 最新BYOK负载 | `load-byok-acceptance-results.json` 于 2026-11-14T08:55:14Z 通过：专用 `*_load_test` MySQL + Redis，20 个账号各配置 1 个加密 BYOK Key，provider 侧观察到 20 个不同凭据账号；固定 10 秒本地 synthetic provider，465 条流/465 次 provider calls，peak=20，activeLoop=311.238s（含清理总耗时 325.273s），remaining=0，0 failures，进程均停止。普通 HTTP 1920 次 P95/P99=711/1001ms；生成 465 次 P95/P99=13874/15046ms。token 仅为本地确定性 estimator，不能当作真实 provider usage；结果不代表真实供应商流延迟、质量或公网容量。 |
| 本机已配置入口 | 2026-11-14 最新复核 `passed`：使用现有 MySQL84 `my.ini` 和官方 datadir 直接启动，数据库版本 8.4.9；Windows 服务控制项本身仍停止，未修改服务 ACL。Go、BFF、Shell、两个 Remote、Console 共6个入口全部HTTP 200；Go确认MySQL/Redis可用、outbox worker就绪，BFF确认 `USER_API_KEY` 且平台模型未配置。真实 owner 登录、会话身份、模型配置脱敏、管理员capabilities和登出均HTTP通过。在线 BYOK Go+BFF 隔离测试库复跑13/13通过。仍未做浏览器渲染/交互、真实外部模型或Judge执行；详见local-startup-results.json及bff-byok-acceptance-results.json。 |
| 微前端资源 | Rsbuild原生Federation配置后，Host与2 Remote的bootstrap/container及每个6项实际依赖均HTTP200、JavaScript类型、可达JSX runtime factory；无lazy proxy或Remote初始HTML chunk依赖，两端同源API代理均返回mysql。启动器already-running分支实测未重复启动。没有执行浏览器渲染或交互。 |
| 契约与管理端分页 | BYOK与账号恢复增加本人配置、内部凭据及恢复接口；面试、报告、资料、岗位、待办、共练和管理端九类长列表（审计、导入、索引、清理、授权、模型运行、来源、配置目录、知识版本）增加有界游标分页契约。限额为1–100条，游标不透明；不传分页参数保留旧响应。API客户端/Go测试覆盖参数边界、旧响应和连续分页；Console使用按需加载。知识版本包含真实MySQL集成覆盖，专用隔离库记录已通过；未配置 `MYSQL_TEST_DSN` 的普通包级运行仍会按约定明确跳过，不能把跳过计为通过；Console浏览器交互仍待验。最新结构基线为145 operations/122 paths（含账号邮箱验证与邮件密码重置）；`pnpm contract:check`检查结构、引用、operationId、路径参数、transport和源码文件标注，不检查运行时路由覆盖或语义兼容。 |

原始证据：[本轮隔离 Go 测试汇总](go-test-final-recheck-clean-20261115-summary.json)、[本轮隔离 Go 测试 JSONL](go-test-final-recheck-clean-20261115.jsonl)、[上一轮隔离 Go 汇总](go-test-final-isolated-refresh5-summary.json)、[Go HTTP（旧版）](api-acceptance-results.json)、[Go HTTP（最终隔离复跑）](api-acceptance-final.json)、[BYOK前BFF HTTP](bff-acceptance-results.json)、[BYOK HTTP（最终隔离复跑）](bff-byok-acceptance-final.json)、[早期负载](load-acceptance-results.json)、[增量流接入后/BYOK前负载](load-streaming-acceptance-results.json)、[最新BYOK负载](load-byok-acceptance-results.json)、[本机启动](local-startup-results.json)、[微前端HTTP资源（最终复跑）](frontend-asset-acceptance-final.json)、[API路由清单](api-route-inventory.md)。测试脚本仅接受显式测试schema和非0 Redis DB；Rabbit测试vhost与业务分开。结果不含密码、cookie、原始隐藏输出或真实私人资料。

## 本轮发现并修复

真实MySQL已有attempt时，PostgreSQL风格JSON路径使后续核心读取失败；已改为JSON_EXTRACT并重新生成sqlc，重放回归通过。负载最初在20并发创建面试时失败：核心事务已借满池并持core锁，catalog又向同池借第二条连接，形成等待。已让catalog在现有Data.sqlTx里查询，冻结计划/活动题/题版本均复用当前事务；真实单连接池回归0.06s通过，随后完整5分钟通过。首次失败原始结果保留在load-first-failure.json。

另修复PDF native解析在worker_threads重复加载导致异常退出，改隔离child进程并剥离业务密钥环境；修复CLARIFY重放返回最小模型上下文会覆盖完整前端query的问题，重放只向客户端另取完整面试。

最终隐私审查发现模型上下文原先携带完整持久化对象，已改显式字段选择：Plan/Question/Training仅带已确认声明和岗位要求，Resume分析只带必要原文，Review仅带固定问答与选定代码/判题摘要；未确认提案、内部hash、Owner、回放/运行记录和未选attempt均排除。真实本地provider请求哨兵覆盖5角色通过；Go上下文及Question提交同时拒绝未确认Claim。普通题面API去除参考解答editorialNotes，真实MySQL已发布题目哨兵测试通过。

本轮另完成私有MySQL FileStore、当前输入意图识别、授权公共证据依赖和本地provider fixture协议SSE题干草稿链路。文件文本先保存、原件失败独立重试，不重复建文本版本；删除/上传互斥并忽略已删版本的迟到回调。分类响应复核当前面试与版本；切换场次清理生成预览，传输失败不残留旧草稿。共享API客户端仅在有body时补JSON Content-Type，避免无body的DELETE被Fastify拒绝。上述功能的HTTP/单元证据已记录，界面行为尚未通过浏览器验证。

资料页analyze/confirm/authorize及岗位页propose/analyze/confirm/status现在绑定发起请求的目标ID和选择序号；A→B→A也会拒绝先前选择的迟到结果。资料删除墓碑阻断迟到回写，删除A不再清空当前B；提交时固定草稿快照并锁定当前选择的编辑，旧请求的成功/错误不覆新选择。创建成功只在选择未变化时自动选中新版本。useGeneration另以场次作用域对象阻断旧场次响应、错误、预览和取消回调覆盖新页面。以上修复只完成源码静态、类型与构建检查，未执行浏览器时序回归。

BYOK主密钥位于私密.env的MODEL_CREDENTIAL_ENCRYPTION_KEY，应与源码包分开备份；只备份数据库密文不足以恢复用户Key。删除Key在主密钥缺失时仍可擦除服务端密文；丢失主密钥后应让用户重输Key。当前已实现旧密钥解密后惰性用新密钥重加密，纯加密轮换单测覆盖错误旧密钥失败、密文/nonce替换和凭据版本保持；隔离MySQL集成回归已确认真实读取、重加密和再次读取成功。生产全表轮换仍需正式运维演练与回滚方案。

备份/恢复：`scripts/backup-careerlab.mjs` 默认写入被忽略的 `.data/backups`，不把原库名写入dump，临时凭据文件置于系统临时目录并清理；恢复校验文件名、字节数和SHA-256，要求显式 `MYSQL_RESTORE_DSN`、随机 `_restore`/`_test` 目标并通过流式输入导入。`node --test scripts/backup-restore.test.mjs` 5/5通过；另在隔离MySQL `careerlab_test` → `careerlab_backup_restore_20261115_test` 上完成实际dry-run及apply，源/恢复库47张表名相同、0行数差异，探针表3行一致，完整证据见`live-backup-restore-acceptance.json`。演练未使用正式业务数据库；验证完的合成探针和临时恢复库将在环境清理阶段删除。主密钥轮换命令测试覆盖错误/重复主密钥拒绝及真实MySQL重加密回归；该本地演练不替代生产轮换运维流程。

最终资源检查确认此前手动安装Federation插件绕过Rsbuild兼容配置，导致lazy compilation及分包依赖错误；已改原生moduleFederation.options并关闭lazyCompilation。三应用类型/构建和实际依赖HTTP检查通过，不能由此推断浏览器功能通过。

## 未采信为通过的范围

- 用户自行配置Key的真实外部三家模型兼容性、文本质量/语义泄题防护、≥20人工案例、成本/区域/保留条款、单/多Agent和检索基线：未完成。个人Key保存不等于供应商余额、权限或质量验证；没有等待平台配置公共Key的流程。
- 安全Judge容器、真实候选代码、隐藏输入/输出攻击及完整资源隔离：未验收，本机JUDGE_URL仍空。
- 浏览器视觉/交互/E2E/键盘/Remote故障隔离与独立发布：未执行。此前本机会话页面访问被明确拒绝，没有改用其他浏览器或file协议绕过。已修复确定的Federation配置及资源依赖问题；HTTP检查不能证明刷新后的渲染。
- 神经Embedding、语义召回质量基线及关键词/向量收益对比、对象存储适配器与断点上传、SMTP邮箱验证与邮件密码重置接口已实现但真实投递未配置/验收；受控邀请恢复、完整运行时客户端/语义契约兼容、跨BFF/MQ/Judge遥测：仍有实现缺口。OpenAPI 3.1结构型TypeScript声明已由 `openapi-typescript` 生成，`pnpm contract:check`比较生成结果并运行结构/source gate；此门禁不验证业务语义或逐接口HTTP兼容。MySQL FULLTEXT/ngram、受限LIKE和本地稀疏词项向量已在生产 `SearchTx` 做RRF并有真实MySQL三来源集成断言；稀疏向量不是语义Embedding。九类管理端长列表已有有界分页契约及Console按需加载；知识版本分页与清理租约已在本轮隔离MySQL实测通过；浏览器交互仍待验。当前账号恢复同时保留登录后签发的自持一次性恢复码（摘要落库、30天有效且遗失后无法自助找回）；SMTP邮箱验证与密码重置令牌只存摘要并一次性消费，但本机未配置SMTP，真实邮件投递和浏览器链接流程未验。已接入的增量流/意图/Agent检索尚缺真实外部模型兼容性、质量和人工基线验收。
- 生产备份权限、撤回墓碑/删除回放、保留期清理SLA、全量密钥轮换运维流程、pprof长期内存/协程/连接回收、HA、公网HTTPS部署与真实本人/同学试点：未验收。真实MySQL轮换回归已通过；隔离备份恢复演练也已通过，但两者都不证明生产灾难恢复或正式轮换运行手册就绪。最新BYOK本地5分钟结果只证明固定synthetic provider下该单机测试条件，不证明生产容量或真实模型性能。

工具环境：Node24.18.0、pnpm11.18.0、Go1.27.4、MySQL8.4.9、Redis8.10.3社区Windows包、RabbitMQ4.2.2/OTP27。MySQL84 Windows服务项当前保持停止；MySQL通过普通用户mysqld进程使用既有配置与正式datadir，Redis/RabbitMQ及应用进程已启动并绑定回环地址。服务ACL未修改；具体路径/密码交付在源码包外私密文件。
