# 实际验证记录

记录日期2026-11-14（Asia/Shanghai）。此页替代早期JSON纵向切片记录；当前运行与以下集成均使用真实MySQL/Redis。未将缺环境的skip、provider fixture或HTTP连通解释为真实模型质量、浏览器或隔离判题验收。

| 检查 | 实际结果与适用范围 |
|---|---|
| Node/TS | `pnpm typecheck` 8任务通过；`pnpm build` 8任务通过；最终 `pnpm test` 10项全部通过，包括UTF8/CRLF/SSE、模式限制、澄清输入裁剪、实际provider请求的隐私哨兵和未配模型真实失败。部分未修改任务使用Turborepo缓存，修改应用实际重建。 |
| Go工程 | 真实MySQL+Redis环境 `go test ./... -count=1` 全包通过（没有用缺环境skip冒充集成）；`go vet ./...` 和API/Judge gateway构建通过。后续catalog单连接回归、CLARIFY双实例回归分别实际MySQL通过。 |
| Go HTTP | 10组全部通过。独立API进程，careerlab_test/Redis15，账号/会话、资料/岗位版本与引用、计划确认、run/回答幂等、撤权、代码快照/选attempt、待办、删源/面试/账号、其他参与者保留与重启。无真实模型/Judge。 |
| Go+BFF HTTP | 9组全部通过，10次显式本地provider调用，7种结构化接口：Resume、JD、Plan、Question、Review、CLARIFY、Training。检查未配模型、授权、确认、引用/缺组空分、重放不重复调用、取消旧题、正式辅助限制、澄清不推进与完整对象重放、训练辅助不覆原答。 |
| MySQL一致性 | 实测事务回滚、唯一约束、双API可见/取消、按版本与冻结hash裁决、报告多版本与精确评分、源/Memory/面试/账号原子删除及晚写屏障。 |
| 精确评分 | math/big.Rat公式/固定维度/题组权重、缺组不归一、选attempt冻结；69及46.50→47等确定性回归。使用结构化fixture评价，不证明真实能力评分有效。 |
| Redis | 真实认证PING；100请求配额只7获准；100账号lease竞争仅1获准，错误token不能释放、正确释放/TTL有实测；普通认证受控fallback、昂贵操作故障关闭。 |
| 共练 | 真实MySQL100请求抢末席：1确认99候补；取消按序递补、截止重开、出席、私人反馈/共享/撤回与Memory生命周期实测。 |
| RabbitMQ | 官方OTP/Rabbit ZIP SHA256核验、便携普通隐藏进程；5672/25672/4369仅loopback，无15672管理网页。独立careerlab_test vhost实际Outbox发布确认→消费→Inbox+1通知；重复delivery仍仅1有效通知。账号屏障加入后复测通过。 |
| 后台 | 真实MySQL来源/逐行导入/审核/批准/索引/撤回/旧事件拒绝/失败重试/清理；耗尽第3次lease后的BUILDING恢复为FAILED并可人工重试。模板/Rubric/原创题协议实际发布冻结；模型metadata幂等/未知null/无正文；删号公共许可保留与私人草稿清理实测。 |
| PDF | 使用明确生成的单页文本PDF和空白PDF，真实父进程→独立child：提取32字符/1页→拒绝扫描空白→重复文本成功；child正常exit。10MiB/50页/50000字、2并发、15s/128MiB V8堆约束；没有OCR或完整恶意PDF安全认证。 |
| Judge工程 | 协议HTTP fixture测试与真实Redis持久token/重启不重复submit/不确定提交SYSTEM_ERROR通过；vet/build通过。未启动真实Judge0、未运行候选代码，未验证禁网/资源/逃逸/Go编译隔离，不能称安全执行通过。 |
| 5分钟模拟负载 | 专用careerlab_load_test+Redis14，20客户端至少循环5分钟（含收尾记录308.641秒），580次结构化生成全部成功，peak provider=20、remaining=0，所有测试子进程已停。普通HTTP2340次，P95=186ms/P99=264ms；生成P95=10499ms/P99=10676ms，provider人为固定10秒。共享每日额度已开启，每账号测试次数低于上限。 |
| 本机已配置入口 | 最新工程实际启动，MySQL/Redis健康、Rabbit worker配置有效；Shell/Console首页、2 RemoteEntry均HTTP200；本机owner经Shell代理登录/退出、Console9项capabilities实际成功。见local-startup-results.json。HTTP不等于浏览器交互。 |
| 微前端资源 | Rsbuild原生Federation配置后，Host与2 Remote的bootstrap/container及每个6项实际依赖均HTTP200、JavaScript类型、可达JSX runtime factory；无lazy proxy或Remote初始HTML chunk依赖，两端同源API代理均返回mysql。启动器already-running分支实测未重复启动。没有执行浏览器渲染或交互。 |
| 契约文档 | 实际125个Go/BFF method+path及2个Judge接口，共127 operation/108路径/123 schema；YAML roundtrip、393本地ref、路径参数required与operationId唯一检查通过。未声称语义lint、客户端生成或全部127接口HTTP通过。 |

原始证据：[Go HTTP](api-acceptance-results.json)、[BFF HTTP](bff-acceptance-results.json)、[负载](load-acceptance-results.json)、[本机启动](local-startup-results.json)、[微前端HTTP资源](frontend-asset-acceptance-results.json)、[API路由清单](api-route-inventory.md)。测试脚本仅接受显式测试schema和非0 Redis DB；Rabbit测试vhost与业务分开。结果不含密码、cookie、原始隐藏输出或真实私人资料。

## 本轮发现并修复

真实MySQL已有attempt时，PostgreSQL风格JSON路径使后续核心读取失败；已改为JSON_EXTRACT并重新生成sqlc，重放回归通过。负载最初在20并发创建面试时失败：核心事务已借满池并持core锁，catalog又向同池借第二条连接，形成等待。已让catalog在现有Data.sqlTx里查询，冻结计划/活动题/题版本均复用当前事务；真实单连接池回归0.06s通过，随后完整5分钟通过。首次失败原始结果保留在load-first-failure.json。

另修复PDF native解析在worker_threads重复加载导致异常退出，改隔离child进程并剥离业务密钥环境；修复CLARIFY重放返回最小模型上下文会覆盖完整前端query的问题，重放只向客户端另取完整面试。

最终隐私审查发现模型上下文原先携带完整持久化对象，已改显式字段选择：Plan/Question/Training仅带已确认声明和岗位要求，Resume分析只带必要原文，Review仅带固定问答与选定代码/判题摘要；未确认提案、内部hash、Owner、回放/运行记录和未选attempt均排除。真实本地provider请求哨兵覆盖5角色通过；Go上下文及Question提交同时拒绝未确认Claim。普通题面API去除参考解答editorialNotes，真实MySQL已发布题目哨兵测试通过。

最终资源检查确认此前手动安装Federation插件绕过Rsbuild兼容配置，导致lazy compilation及分包依赖错误；已改原生moduleFederation.options并关闭lazyCompilation。三应用类型/构建和实际依赖HTTP检查通过，不能由此推断浏览器功能通过。

## 未采信为通过的范围

- 真实外部模型、真实文本质量/语义泄题防护、≥20人工案例、成本/区域/保留条款、单/多Agent和检索基线：未完成。
- 安全Judge容器、真实候选代码、隐藏输入/输出攻击及完整资源隔离：未验收，本机JUDGE_URL仍空。
- 浏览器视觉/交互/E2E/键盘/Remote故障隔离与独立发布：未执行。此前本机会话页面访问被明确拒绝，没有改用其他浏览器或file协议绕过。已修复确定的Federation配置及资源依赖问题；HTTP检查不能证明刷新后的渲染。
- 逐token delta/citation、向量/RRF、四Agent公共检索依赖、FileStore、邮件或邀请恢复、契约自动生成与统一分页、跨BFF/MQ/Judge遥测：仍有实现缺口。
- 完整备份恢复/撤回回放、保留期清理SLA、pprof长期内存/协程/连接回收、HA、公网HTTPS部署与真实本人/同学试点：未验收。20模拟流不是生产容量或真实模型性能。

工具环境：Node24.18.0、pnpm11.18.0、Go1.27.4、MySQL8.4.9、Redis8.10.3社区Windows包、RabbitMQ4.2.2/OTP27。Windows本机服务以普通隐藏进程启动，未添加自动启动Windows服务，旧MySQL84保持停止；具体路径/密码交付在源码包外私密文件。
