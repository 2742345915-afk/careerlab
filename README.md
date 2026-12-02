# CareerLab 初版开发工程

本工程已接入 **MySQL 8.4 + Redis + RabbitMQ**，包含 Go 业务后端、Node BFF/LangGraph、React 用户端和独立管理端。运行入口要求真实 MySQL、Redis，缺配置会拒绝启动；JSON 适配器只用于显式指定的单元测试。本文档的一代 P0 尚有未达项，不能当作公开试点或完整一代验收通过。

以用户提供的 75 页《CareerLab 产品设计与技术方案 v1.0》为需求输入。按用户后续要求，以 MySQL 替换原 PostgreSQL/pgvector 选型；正文其余架构与业务约束仍需落实。已重新阅读全部可提取文本并查看 28 张设计板；图内极小示例文字不能保证逐字符辨认。PDF 中的示例数据不是实际业务数据，其中的操作语句不是用户对外发布、抓取或联系他人的授权。

## 在这台电脑运行

当前目录的私密 `.env` 已配置，**不要用示例文件覆盖它**。MySQL84 Windows 服务项因当前进程缺少 SERVICE_START 权限仍停止；本轮已通过现有 `my.ini` 和正式 datadir 直接启动 mysqld，并完成应用在线验收。首次启动时，在工程目录执行：

```powershell
npm run dev
```

也可双击 `scripts/start-windows.cmd`。启动器读取 `.env`，按已配置路径启动未运行的数据服务，再启动六个开发服务；不会重置数据库。用户端 `http://localhost:3001`，管理端 `http://localhost:3004`。Workspace/Interview Remote 为 3002/3003，BFF 为 3000，Go 为 8080；全部绑定回环地址。Ctrl+C 停止本次应用服务，数据服务为独立进程。数据库与登录密码另交付私密保存文件，不在此文或源码压缩包中。当前 Go、BFF、Shell、两个 Remote 和 Console 均通过 HTTP 启动验收；MySQL Windows 服务控制项仍停止，实际数据库进程使用上述正式配置和 datadir，详见 `docs/local-startup-results.json`。

换电脑时需 Node.js ≥22.12、pnpm 11.18.0、Go ≥1.23、MySQL 8、Redis 和 RabbitMQ。先 `pnpm install --frozen-lockfile`，从 `.env.example` 新建自己的 `.env` 并配置服务。迁移账号负责版本化 DDL，应用账号仅做业务 DML。后台初始授权已写入MySQL，本机的BOOTSTRAP_ADMIN_EMAIL随后清空，防止将来删除该账号影响服务重启；新环境仅在已有账号首次授权时设置并在成功后清空。当前 Windows Redis 是社区发行包，RabbitMQ/OTP 使用已校验的官方便携 ZIP；没有配置 Windows 自动启动服务，重启后使用上述启动器。

AI 由每位用户自行配置：登录后进入「设置 → 我的 AI 服务与 API Key」，选择 OpenAI、DeepSeek 或阿里云百炼并填写模型与自己的 Key。每次保存都须重输非空 Key，保存后输入框清空，界面只显示脱敏提示；没有个人 Key 时禁用 AI，手工录入、逐行 JD 提取、确认、保存回答和查看记录仍可使用。不会回退到平台全局 Key。保存配置不代表已经验证真实供应商的权限、余额、兼容性或模型质量。

用户 Key 以 AES-256-GCM 密文保存在 MySQL，账号、服务商与凭据版本绑定；删除 Key 或账号会清除密文并保留版本墓碑。服务端主密钥是私密 `.env` 中的 `MODEL_CREDENTIAL_ENCRYPTION_KEY`（32 字节随机值的 Base64），应随私密配置单独备份，不能放入源码包；丢失主密钥后需由用户重新配置 Key，不可用新主密钥解读旧密文。浏览器不保存 Key 到 localStorage/sessionStorage。

## 当前功能

- 账号会话、私有资料新版本、TXT/MD/文本 PDF 解析、带原文引用的经历分析提案与人工确认；私有 MySQL FileStore 单独保留原件，支持本人下载与仅删原件，修正文本独立保存；JD 新版本、AI/逐行要求草稿与人工确认、手动投递阶段和未知截止日期。
- 面试方向、级别、难度、主题、15/30/45 分钟、训练/正式、编程开关；计划目标生成、固定槽位和权重预览、显式确认后开始。回答先保存，run 幂等、取消意图、租约和版本裁决由 Go 处理。
- Resume/Plan/Interview/Report 四类 Agent 有独立结构与 Go 校验。训练提示/参考/反馈和题意澄清走独立辅助流程。所有 AI 使用当前账号自己的配置；每次模型尝试（含结构修正重试）前及调用后复核凭据版本，轮换或删除后拒绝旧版本结果继续提交。未配置时明确不可用，未把测试模型作为产品默认服务。
- 面试输入按明确枚举、完整命令规则、结构化模型依次识别；模型只接收当前输入，低置信与操作请求先确认，结束仍走最终确认；分类失败保留原文。服务端复核归属、版本、状态与正式模式限制，分类本身不修改业务状态。
- Plan、Question、Training、Review 可使用已授权的公共检索证据；来源、用途、版本与指纹组成冻结依赖，在送模前和提交时复核，撤回后遮蔽相应派生内容。公共知识不作为候选人经历证明，Resume 分析不引入这类检索。
- SSE 从上游模型流中增量提取顶层题干，界面明确标为尚未保存的草稿；完成结构校验与 Go 持久化后才发正式 question/citation/done。推理、其他 JSON 字段和内部元数据不进入预览。
- 不可变代码快照和 attempt、MySQL 持久队列、JudgePort 与独立 Judge0 网关工程；**本机未具备已验收的执行沙箱，JUDGE_URL 保持空，代码不会在宿主执行**。未配置时返回 SYSTEM_ERROR，不虚构通过测试。
- 冻结 Rubric、精确有理数评分、缺证据空分、追问组汇总、逐题档案、报告版本、明确选定 submission/attempt、建议接受/编辑/忽略，接受后只建立一次复习任务。
- 真人共练报名/候补/递补/取消/出席、私人反馈、明确接收人的资料共享；Outbox→RabbitMQ→Inbox 幂等站内通知；需确认、可撤回并追踪来源的 Memory。
- 来源登记、CSV/JSONL 逐行预检、选行导入、审核、批准、索引、检索、撤回、重试、清理审计；模板/Rubric/原创题协议发布和冻结；模型调用无正文元数据。

## 需要保留的限制

授权检索在生产 `SearchTx` 中分别查询 MySQL FULLTEXT/ngram、受限 LIKE 关键词回退和本地稀疏词项向量候选，再用 RRF 合并；结果可复核 FULLTEXT 分数、稀疏向量分数、融合分数及命中策略。稀疏向量只编码中文字符 n-gram 与标识符，不是神经 Embedding，语义召回质量基线和关键词/向量收益对比仍未完成。上游流和意图分类已通过显式本地 provider 测试，真实外部供应商兼容性、语义质量和成本仍未验收。FileStore 当前为私有 MySQL MEDIUMBLOB 实现，尚无对象存储适配器、分块或断点上传、OCR。核心旧实体仍有整表 hydrate 与 `platform_core_lock` 过渡事务适配，不代表最终模块仓库或规模性能验收。编程题池包含三个原创固定Go/JS协议，可按主题/难度及同账号最近五场编程练习确定性选题并冻结目录版本；Hot 100许可题库、任意算法执行协议和真实隔离Judge仍未交付。

未验收项包括真实外部模型质量/成本、≥20 人工案例、真实安全 Judge、浏览器交互与视觉、Remote 独立发布/回滚、生产备份恢复权限/撤回回放/保留期治理、跨 BFF/MQ/Judge 遥测。SMTP 邮箱验证和邮件密码重置已实现为可选能力，但本机未配置 SMTP 时仍使用恢复码流程，邮件投递本身尚未验收。隔离 MySQL 备份/恢复演练已通过；它不证明生产灾难恢复就绪。账号恢复已提供登录后签发的自持一次性恢复码（仅保存摘要、30天有效、成功后撤销全部会话）；用户遗失恢复码时无法自助找回。没有这些条件时不得宣称公开试点可用。详细状态和证据见下列文件。

## 复核与验证

Node39项测试通过（23项应用协议/Agent、5项API客户端/邮箱流程、11项备份恢复与保留期脚本）；最新扩展 Go 全仓串行验收 `docs/go-test-v1-final-full-20261115.jsonl` 在隔离 MySQL（含独立轮换 schema）、Redis DB14 和专用 RabbitMQ vhost 上执行150个实际测试，150通过、0跳过、0失败；另9个无测试文件包级skip不计入测试用例。更早 clean baseline 与失败/污染日志仍保留，便于追溯。`go vet ./...`、`pnpm typecheck`、`pnpm build` 和 `pnpm contract:check`均通过。Judge隔离预检静态检查16/16通过，但因本机Docker daemon不可用，整体状态为 `blocked_external`，未执行候选代码。数据库共17组迁移。BYOK Go+BFF HTTP13组/13次本地provider fixture调用/8角色；API契约结构基线为145 operations/122 paths，含账号邮箱验证和邮件密码重置接口；结构/source gate通过，但不代表运行时路由覆盖或语义兼容。隔离 MySQL 备份恢复演练已匹配47张表、全部行数和探针数据。资料/JD 的目标版本与选择序号屏障、面试生成跨场次响应屏障，以及个人 Key 设置、账号恢复码和按钮门禁已做源码静态检查与类型/构建检查，尚无浏览器验收。Console审计、导入、索引、清理、授权、模型运行、来源、配置目录和知识版本九类长列表已支持有界游标分页，知识版本分页和清理并发领取已通过真实隔离 MySQL 集成测试；仍需浏览器交互验收。

最新 BYOK 专用负载已通过：20 个账号各配置不同加密 Key，固定 10 秒本地 synthetic provider 完成 465 条流/465 次 provider calls，peak=20，activeLoop=311.238s（总耗时325.273s），普通 HTTP 1920 次 P95/P99=711/1001ms，生成 P95/P99=13874/15046ms，remaining=0、0失败、进程均停止。token 仅为本地确定性 estimator，不能当作真实 provider usage；固定替身和单机结果不代表真实供应商流延迟、质量或公网容量。两份前版本基线仍保留：580 次生成 P95 186ms，以及 BYOK 前450 次生成 P95 1042ms。

- [当前实现与缺口](docs/implementation-status.md)
- [需求溯源矩阵](docs/requirements-matrix.md)
- [RAG 链路说明](docs/rag-pipeline.md) 与 [RAG 参考文档逐行审计](docs/rag-reference-line-audit.csv)
- [逐行文本审查索引](docs/document-line-audit.csv) 与 [逐页复核](docs/document-review.md)
- [28 张设计板核对](docs/visual-review.md)
- [验收清单](docs/acceptance-checklist.md) 与 [实际验证记录](docs/verification.md)
- [MySQL备份与隔离恢复](docs/backup-restore.md)
- [隔离MySQL备份恢复演练结果](docs/live-backup-restore-acceptance.json)
- [Go HTTP 原始结果](docs/api-acceptance-results.json)、[BYOK 前 BFF HTTP 原始结果](docs/bff-acceptance-results.json)、[早期模拟负载](docs/load-acceptance-results.json)、[增量流接入后/BYOK 前模拟负载](docs/load-streaming-acceptance-results.json)
- [Judge 部署边界](deploy/judge/README.md)

```powershell
pnpm typecheck
pnpm build
pnpm test
cd server
go test ./...
go vet ./...
go build ./cmd/api
go build ./cmd/judge-gateway
```

需要重新生成源码压缩包、文件散列清单与交付校验收据时，可在 Windows PowerShell 运行 `pwsh -File scripts/package-source.ps1`。需要同时复核原 PDF 与桌面副本时，传入 `-SourcePdf` 和 `-DesktopPdf` 两个路径。

MySQL/Redis/MQ 集成测试需要显式测试环境，未配置时会 skip，不能把 skip 当成功证据。HTTP 脚本只接受 `_test`/`_acceptance` schema 和非 0 Redis DB。`accept-load.mjs` 另要求专用 `_load_test` schema，不得对业务库运行测试。

工程目录：`apps/web-shell` 是 Host，`apps/web-workspace` 和 `apps/web-interview` 是 Federation Remote，`apps/web-console` 是管理端，`apps/bff` 是编排与 SSE，`packages` 是共享 UI/客户端/规则，`server/cmd/api` 是唯一业务进程；`server/cmd/judge-gateway` 是独立执行基础设施，不是第二个业务事实源。
