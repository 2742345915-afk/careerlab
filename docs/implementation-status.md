# 当前实现覆盖与一代未达项

核对：2026-11-15。以75页PDF正文、28板与当前源码/实际测试为依据；用户后续的MySQL+Redis要求覆盖原PG选型。主要业务工程已实现；本机正式 MySQL datadir 经现有配置直启，Go、BFF、Shell、两个 Remote 与 Console 均通过 HTTP 启动验收。MySQL84 Windows 服务项仍因当前进程无 SERVICE_START 权限而停止。**一代P0尚未全部验收通过**。不能以构建成功、测试provider、源码中的接口或本机端口就绪代替真实模型、浏览器、安全判题和公开试点。

| 范围 | 当前实际实现与证据 | 仍欠缺或未验证 |
|---|---|---|
| 工程与前端 | pnpm/Turborepo、React/TS、Federation Host+2 Remote、独立Console、共享UI/API/流/规则；8项类型/构建任务通过；资料/JD异步结果绑定目标ID及选择序号，覆盖A→B→A并保护草稿；面试生成跨场次响应屏障已静态/type/build检查 | 上述界面竞态修复尚无浏览器回归；视觉、键盘可访问、Remote故障隔离/独立发布/回滚未验 |
| 后端事实源 | 唯一Go cmd/api + Gin组装；真实MySQL8.4，17组版本化迁移、sqlc；独立应用/迁移/测试账号；缺MySQL/Redis拒绝启动 | 旧核心Data callback仍整表hydrate+core锁；尚未完全分解为模块窄仓库；不能声称规模扩展完成 |
| 数据基础设施 | Redis认证、原子每日额度+账号lease，昂贵模型故障关闭；RabbitMQ回环、独立业务/测试vhost，真实Outbox确认发布/Inbox幂等通知 | 无生产HA/持久Redis配置；本机由隐藏普通进程运行，非Windows自动启动服务 |
| 账号 | PBKDF2/哈希session、注册登录退出、Cookie/Origin；当前密码+DELETE确认删除账号，撤全部session和个人内容；登录后可用当前密码签发仅显示一次的高熵恢复码，摘要落MySQL、30天过期，恢复时原子轮换密码并撤全部session；SMTP 可选的邮箱验证、邮件密码重置已实现，令牌只存 SHA-256 摘要、一次性消费并过期；未配置邮件时可通过 `REGISTRATION_INVITE_CODE` 或逗号分隔的 `REGISTRATION_INVITE_CODES` 开启受控注册，`auth/options`、注册接口和 Web 注册页已同步；同事务/回滚/他人保留/迟到写与恢复码复用/过期实测 | 本机未配置 SMTP，邮件投递与浏览器链接流程未验；邀请码轮换集仍是部署配置，尚未实现数据库持久化、次数/过期管理和后台管理界面；恢复码遗失后无法自助找回；仅本机开发，不是公开账号服务 |
| 二期桌面 | 新增 `apps/desktop` Electron Main/Preload 安全骨架、单实例、CSP/导航边界、受控文件选择/保存、通知、外链和运行时 API 配置；新增 `packages/desktop-bridge` 类型化 IPC；桌面构建复用 `web-shell`、`web-workspace`、`web-interview`，将两个 Federation Remote 固化到本地 `renderer/remotes/`，生成 `remote-manifest.json` 并在 Electron 启动前逐文件校验版本、大小和 SHA-256；已用官方 Electron 运行时生成 Windows x64 便携目录和 ZIP，并解压到 `apps/desktop/release/` | Electron 二进制签名/正式安装器、更新回滚、真实桌面交互和文件/通知端到端仍待完成；便携包已通过文件结构、Remote manifest 与 SHA-256 校验，未把无显示会话下的启动测试当作完整 UI 验收 |
| 个人AI配置（BYOK） | 每用户Settings选择OpenAI/DeepSeek/阿里云百炼、模型与自己的Key；每次保存重输非空Key，password输入保存后清空、GET只回脱敏提示，不写浏览器本地存储；MySQL AES-256-GCM密文绑定账号/服务商/版本；无全局Key fallback；每次模型attempt及调用后复核凭据版本，换钥/删钥阻断旧版本结果；未配置禁AI，手工录入/确认/建面试/保存回答/查看保留；支持配置新旧主密钥的惰性轮换，凭据版本不变 | 真实三家供应商兼容/权限/余额/成本/质量未验；BYOK HTTP已完成13组本地fixture验收，最新5分钟负载已在固定synthetic provider上通过，但不代表真实供应商。已修复轮换时先清零明文缓冲、再生成新密文导致读取失败的缺陷；真实MySQL集成回归确认旧密钥解密、新密钥重加密、再次读取成功且凭据版本不变。主密钥位于私密.env，须独立备份 |
| 资料 | TXT/MD/文本PDF服务端提取；10MiB/50页/5万字；独立子进程2并发、15s和堆限制；新版本/原文对照/模型授权；AI提案精确quote+hash、人工确认声明；私有MySQL MEDIUMBLOB FileStore经Store边界存原件，独立元数据/本人下载/仅删原件；原件不自动送模 | 无OCR/加密PDF支持，失败明确；无对象存储适配器、分块/断点上传与完整文档处理队列；真实提取质量未验 |
| 岗位 | 不可变JD版本、手动阶段与版本冲突、可空截止日期、来源URL不采集；逐行或AI草稿引用原文后人工确认；单次模型授权 | 真实JD提取质量未验；岗位没有独立复杂授权/归档生命周期 |
| 计划 | 方向/级别/难度/主题/模式/时长/题量/编程开关；Plan Agent仅定制固定slots目标，可使用经授权的公共经历检索作选题启发；Go固定权重与版本，显式确认才能start | 缺真实不同简历的人工对照；公共知识不能代替候选人已确认经历 |
| 动态问答 | 稳定回答先保存，requestId/expectedVersion、账号/会话唯一run、取消意图、租约、旧结果拒绝、固定题组与追问2次预算；输入按明确枚举/完整命令规则/结构化模型识别，仅当前文本送模；非回答与低置信建议须确认、结束须最终确认；Go/BFF复核归属/版本/状态/正式限制，失败保留原文 | 真实意图分类质量、模糊输入人工基线与不同供应商兼容性未验；分类不自动执行删除操作 |
| 辅助 | TRAINING HINT/REFERENCE/FEEDBACK；正式允许CLARIFY，输入仅题干、每题3次、不写原答或推进题目；正式拒绝其他辅助 | 澄清自由文本不泄题由prompt约束，未有真实模型人工安全案例；不能保证语义不泄露 |
| 四Agent/BFF | Resume/Plan/Interview/Report独立有界LangGraph结构、一次schema修正、Go回验；另JD/辅助/意图；所有模型调用只取当前用户Key，并于每次attempt前/调用后复核版本，无全局fallback；模型运行由Go/Redis账号级分布式租约裁决，跨BFF实例和重启不依赖进程内状态；超时/断开取消；无正文metadata；本地provider fixture发出协议SSE增量，提取顶层题干作未保存草稿，Go提交后才发正式question/citation/done | 用户自行配置Key；真实外部provider的流兼容/语义质量未验；metadata未知cost/usage保持null；完整成本/token预算与供应商条款未验 |
| 检索/Memory | 当前授权、用途、同版本索引就绪、撤权即时排除；生产SearchTx对MySQL FULLTEXT/ngram、受限LIKE关键词回退和本地稀疏词项向量候选执行RRF，结果带FULLTEXT/向量/融合分数及策略来源；PLAN/QUESTION/TRAINING/REVIEW接授权公共证据，冻结来源/版本/hash依赖并于送模与提交复核，撤回遮蔽派生内容；Resume分析不引入公共检索；Memory偏好/历史需确认，有来源/撤回/删除追踪 | 稀疏词项向量不是神经Embedding；语义召回质量基线、关键词/向量收益对比仍未验；公共知识不作候选人经历证明，Memory不作评分证据 |
| 编程 | 三个独立原创Go/JS协议；不可变 `problems[]` 目录元数据与发布快照；按主题/难度和同账号最近5场排除的确定性分级选题，冻结ProblemID、目录版本与 `problemSelectionFallback`；不可变submission、独立attempt、样例/正式分离、明确选择attempt；MySQL有界持久调度、私密token恢复、跨进程晚结果裁决；`TestMySQLProblemPoolSelectionFallbacksAndFrozenCatalogVersion` 与 `TestBuiltInProblemRegistryPublicMetadataAndHiddenDataBoundary` 已在独立隔离 MySQL 验收通过 | Hot100/第三方题库、任意算法协议、隐藏集编辑器及真实安全Judge/候选代码执行仍未验；缺部署条件时JUDGE_URL保持空，SYSTEM_ERROR不扣代码分 |
| Judge工程 | 独立Judge0 HTTP gateway、固定驱动/比较/聚合、Redis持久token、禁网/资源请求字段；HTTPfixture/真实Redis恢复测试与编译通过 | 本机无Docker/WSL发行版/Hypervisor，未跑容器与隔离；4KiB输出/Go编译阶段分离等须真实安全验收 |
| 评分/报告 | 冻结Rubric/slots、math/big.Rat精确公式、最终舍入、缺必要组null、不临时归一；group汇总、逐题原答/参考条件/替代、版本化报告、固定代码与attempt | 模型维度打分仍需人工质量验证；执行未就绪不出可信完整分；无成绩/录取效果声明 |
| 复习 | 建议accept/edit/ignore，确认只产1任务，用户编辑/完成/删除；可带来源到新练习 | 部分复练主题/报告导出体验与浏览器未验 |
| 共练/通知 | 草稿/发布、容量/截止、100末席竞争1确认99候补、取消递补/出席；已报名后扩容须显式确认、截止前按FIFO递补且与变更通知同事务；私人反馈、明确recipient共享；真实MQ通知幂等 | 缩容拒绝、截止后只能显式重开；无浏览器/实际同学试点；未配置外部邮件提醒，不声称已联系参与者 |
| 后台 | 来源登记、CSV/JSONL逐行预检、部分导入/重试、审核批准索引/撤回清理审计；失败保存非敏感码并在列表展示，保留capability校验后可显式重试；成功清理错误码；capabilities不授权私人全文；模板/Rubric发布冻结真实影响业务；模型metadata展示 | 复杂采集连接器未启用，许可未获得不抓取；A06不支持任意算法驱动；生产审计/任务规模和保留策略未验，清理错误码和重试入口仍待浏览器交互验收 |
| 删除 | 源删除遮蔽派生、保留独立原答；Memory撤来源；面试删除清题答/辅助/代码/报告/分享/待办，账号删除匿名墓碑与跨模块同事务清理；原件BLOB与元数据随源/账号同事务清理，仅删原件保留文本并留墓碑防重新附加；Key单独删除/删号清密文与nonce并递增版本；读/送模/晚写屏障 | 在线事务不清除用户已导出副本/外部模型保留；24h全派生清理SLA、日志14天、备份30天及恢复回放未完整落地 |
| 契约/遥测 | 运行时TS/Zod/Go校验、错误code、实际路由清单和OpenAPI更新；BYOK与账号邮箱验证/邮件密码重置新增本人配置、内部凭据及恢复接口；面试、报告、资料、岗位、待办、共练及Console审计、导入、索引、清理、授权、模型运行、来源、配置目录和知识版本九类管理端长列表支持有界游标分页，工作台/Console按需加载；当前契约门禁为145 operations/122 paths；`pnpm contract:check`生成共享结构类型并通过OpenAPI结构/source gate，但不校验运行时路由覆盖或语义兼容；Go OTel无正文元数据、模型耗时/usage | 未完成从OpenAPI生成完整运行时客户端/全接口兼容门禁；BFF/MQ/Judge全链路trace/pprof资源观测未验 |
| 负载 | 最新 BYOK 专用 `*_load_test`：20 个账号/20 个不同加密 Key，固定 10 秒本地 synthetic provider，465 条流/465 次 provider calls，peak=20，activeLoop=311.238s（总耗时325.273s，含清理），普通 HTTP 1920 次 P95/P99=711/1001ms，生成 P95/P99=13874/15046ms，remaining=0、0失败、进程均停；token 仅本地确定性 estimator，不是 provider usage。另保留前版本580/450生成基线 | 真实外部供应商流延迟/质量、公网容量、pprof内存/协程/连接长期回收、完整队列故障面仍未验 |
| 后续端 | 明确保留Electron/RN/语音/按需服务拆分在后续代 | 不把图板当已实现；不是缩减初代P0 |

完整需求保留在 requirements-matrix.md；T01–T30与V01–V21仍逐项标记，不删除未达项。document-line-audit.csv提供全部1322提取行的原文及实现/不足定位，document-review.md逐页复核；这些索引不等于自动验证通过。

本轮Node39项通过（23项应用协议/Agent、5项API客户端/邮箱流程、11项备份恢复与保留期脚本）；最新扩展 Go 全仓串行验收[记录](go-test-v1-final-full-20261115.jsonl)在隔离MySQL/Redis/专用RabbitMQ上执行150个实际测试，150通过、0跳过、0失败（9个无测试文件包级skip不计）；历史 clean baseline 与失败日志保留。`go vet ./...`、`pnpm typecheck`、`pnpm build`、`pnpm contract:check`均通过。新增知识版本分页、清理并发租约、题池和空库主密钥轮换均由真实隔离MySQL测试覆盖。Judge静态预检16/16通过，但Docker daemon不可用、整体状态`blocked_external`。BYOK HTTP13组/13次fixture调用/8角色；分页HTTP测试通过，包含Console九类长列表。邮箱接口已接入前端客户端，SMTP真实投递仍未配置/验收。Go race detector因Windows环境未启用CGO且无C编译器未运行；真实浏览器验收仍未完成。细节与适用范围见[verification.md](verification.md)。

本轮增补：共练已有报名后扩容须显式确认，截止前按 FIFO 候补并把变更/递补通知写入同一事务；缩容拒绝，截止后由组织者显式重新开放。管理端清理任务现在保存和展示非敏感失败码，并在保留对象权限检查后支持重试；失败码在成功后清除。`scripts/prune-backups.mjs` 提供30天保留期的默认 dry-run 和显式 `--apply` 清理，manifest/大小/SHA-256 校验失败的备份不会删除；6项保留期脚本测试通过，另有5项备份恢复脚本测试通过。上述清理工具和重试入口不等同于自动调度、生产保留治理或浏览器验收。
