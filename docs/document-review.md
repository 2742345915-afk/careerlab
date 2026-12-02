# 产品全文二次复核

复核对象为75页原PDF，正文p.1–47和设计板p.48–75。已再次完整阅读可提取文本，逐页对照实现/测试，并另看28张图板；图内极小号示例不能保证逐字辨认。原始文本含页脚与下一页标记同处一行的情况，CSV保留整行并标记边界后的页码，避免遗漏任一原始字符。

本次提取共 **1322 行、42515 字符**；CSV行数严格等于提取行数，每行保留原文、专题、实现路径和不足。行索引的状态是本次人工专题复核的定位结果，部分关键词规则补充具体缺口；它不是自动化功能测试，不能将1322行存在等同于1322项验收通过。封面、目录、脚注、设计示例和二至四代也保留，不强行转成初代业务需求。

统一为LF换行后的UTF-8文本SHA256（非原文件字节哈希）：`bf69ab6337206d511bdd211afe23f4856a46c049877286033db3c0ebbde717ff`。原PDF已复制到桌面并核对文件SHA256。原文PostgreSQL/pgvector属于原方案；用户后续明确要求MySQL+Redis，因此实际实现用MySQL，并增加本地稀疏词项向量候选；它编码中文字符n-gram与标识符，不是神经Embedding或语义同义召回。

本轮工程证据：Node39项通过（23项应用协议/Agent、5项API客户端/邮箱流程、11项备份恢复与保留期脚本，其中备份恢复5项、保留期6项）；最新扩展 Go 全仓日志`go-test-v1-final-full-20261115.jsonl`在隔离MySQL/Redis/专用RabbitMQ上有150个实际测试，150通过、0跳过、0失败；历史 clean baseline 与失败/污染日志仍保留。`go vet ./...`、前端 typecheck/build 与契约门禁通过；Judge静态预检16/16通过，但Docker daemon不可用，整体为`blocked_external`；17组迁移；BYOK Go+BFF HTTP最终13组/13次本地provider fixture调用/8角色；管理端九类长列表已加入有界游标分页；API契约结构基线为145 operations、122 paths，结构/source gate通过但不校验运行时路由覆盖或语义兼容。最新BYOK专用`*_load_test`亦通过：20账号/20个不同加密Key、465 streams/provider calls、peak20、activeLoop311.238s（总耗时325.273s）、普通P95/P99 711/1001ms、生成P95/P99 13874/15046ms、0失败且进程停止；token为本地确定性估算，不是provider usage。隔离MySQL备份恢复dry-run/apply也通过（47表/行数/探针一致），证据见`live-backup-restore-acceptance.json`。MySQL FULLTEXT/LIKE与本地稀疏词项向量RRF已接入；它不是神经Embedding，语义召回基线未验。SMTP 邮箱验证和密码重置接口及前端客户端已接入，但本机未配置 SMTP，真实投递和浏览器验收未完成。固定synthetic provider与单机结果不代表真实外部模型/Judge与浏览器验收。本轮还实现已有报名场次显式扩容、截止前FIFO递补与事务通知、管理端清理失败码及权限重试，以及30天备份清理工具（默认dry-run，显式`--apply`，manifest校验）；这些均不等同于浏览器、生产调度或完整保留治理通过。

| PDF页 | 专题 | 当前结论 | 定位/证据 | 未达项或说明 |
|---|---|---|---|---|
| 1 | 文档与目录 | 需求输入 | `docs/requirements-matrix.md` | 设计稿、索引及示例说明；无业务验收结论 |
| 2 | 文档与目录 | 需求输入 | `docs/requirements-matrix.md` | 设计稿、索引及示例说明；无业务验收结论 |
| 3 | 文档与目录 | 需求输入 | `docs/requirements-matrix.md` | 设计稿、索引及示例说明；无业务验收结论 |
| 4 | 文档与目录 | 需求输入 | `docs/requirements-matrix.md` | 设计稿、索引及示例说明；无业务验收结论 |
| 5 | 执行摘要与架构决策 | 部分落实 | `README.md;server/internal/bootstrap/runtime.go` | MySQL替换原PG遵循用户修订；仍有完整P0缺口 |
| 6 | 执行摘要与架构决策 | 部分落实 | `README.md;server/internal/bootstrap/runtime.go` | MySQL替换原PG遵循用户修订；仍有完整P0缺口 |
| 7 | 用户与验证假设 | 待真实试点 | `docs/verification.md` | 未联系真实同学、未构造用户增长或效果数据 |
| 8 | 用户与验证假设 | 待真实试点 | `docs/verification.md` | 未联系真实同学、未构造用户增长或效果数据 |
| 9 | 一代P0范围与默认参数 | 部分落实 | `server/internal/app/interview.go;apps/web-interview/src/pages/Setup.tsx` | 初版保留全部P0范围；不能把工程切片当完整一代 |
| 10 | 一代P0范围与默认参数 | 部分落实 | `server/internal/app/interview.go;apps/web-interview/src/pages/Setup.tsx` | 初版保留全部P0范围；不能把工程切片当完整一代 |
| 11 | 角色与权限 | 实现并有局部测试 | `server/internal/modules/admin;server/internal/app/account.go` | 后台capability不授予私人正文；浏览器尚未验 |
| 12 | 账号、资料、经历、JD | 部分落实 | `server/internal/app/resources.go;server/internal/app/jobs.go;apps/bff/src/document-parser.ts;server/internal/modules/documentfile;server/internal/app/account.go` | PDF/AI提案/版本/确认和私有MySQL原件FileStore已接；账号已接可选SMTP邮箱验证/密码重置接口，邮件投递未配置；云对象存储适配器、分片续传和OCR未完成 |
| 13 | 账号、资料、经历、JD | 部分落实 | `server/internal/app/resources.go;server/internal/app/jobs.go;apps/bff/src/document-parser.ts;server/internal/modules/documentfile;server/internal/app/account.go` | 原件本人附件下载/SHA256/不可变/删源删号同事务擦除有MySQL/BFF证据；邮箱令牌只存摘要且一次性消费；本机未配置SMTP，恢复码遗失仍无法自助找回，浏览器版本比较未验 |
| 14 | 个性化计划与面试输入 | 实现并有局部测试 | `server/internal/app/plan_agent.go;apps/bff/src/plan-agent.ts` | 固定slots/weights，显式确认；自然语言模糊意图和真实模型质量未验 |
| 15 | 个性化计划与面试输入 | 实现并有局部测试 | `server/internal/app/plan_agent.go;apps/bff/src/plan-agent.ts` | 固定slots/weights，显式确认；自然语言模糊意图和真实模型质量未验 |
| 16 | 经历深挖与追问 | 实现并有局部测试 | `server/internal/app/interview.go;apps/bff/src/agent.ts` | 引用与2次预算有校验；真实追问质量/20人工样本未验 |
| 17 | 现场编程与Judge | 部分落实 | `server/internal/modules/coding;server/internal/modules/codingprotocol;server/internal/judgegateway;deploy/judge/README.md` | 三个原创固定Go/JS协议与按主题/难度/近期排除的冻结题目选择已实现；真实隔离Judge/Hot100许可题库未交付 |
| 18 | 现场编程与Judge | 部分落实 | `server/internal/modules/coding;server/internal/modules/codingprotocol;server/internal/judgegateway;deploy/judge/README.md` | 三个原创固定Go/JS协议与按主题/难度/近期排除的冻结题目选择已实现；真实隔离Judge/Hot100许可题库未交付 |
| 19 | 评分、逐题档案与复习 | 实现并有局部测试 | `server/internal/modules/assessment;apps/bff/src/report-agent.ts` | 精确权重与缺组空分有实测；真实模型评价质量未验 |
| 20 | 评分、逐题档案与复习 | 实现并有局部测试 | `server/internal/modules/assessment;apps/bff/src/report-agent.ts` | 精确权重与缺组空分有实测；真实模型评价质量未验 |
| 21 | 共练、通知与共享 | 实现并有局部测试 | `server/internal/modules/practice;server/internal/platform/outbox` | 真实100并发末席与Rabbit重复投递已测；已有报名扩容显式确认、截止前FIFO递补与事务通知已测；截止后不自动递补且缩容拒绝；浏览器及完整运营未验 |
| 22 | 后台治理与资料导入 | 部分落实 | `server/internal/modules/admin;server/internal/modules/knowledge;apps/web-console` | 来源/行预检/审核/索引/撤回实测；批量治理与生产审计保留仍需完善 |
| 23 | 后台治理与资料导入 | 部分落实 | `server/internal/modules/admin;server/internal/modules/knowledge;apps/web-console` | 来源/行预检/审核/索引/撤回实测；批量治理与生产审计保留仍需完善 |
| 24 | 前端、Monorepo与多端 | 部分落实 | `apps/web-shell;apps/web-workspace;apps/web-interview;packages` | Web构建通过；浏览器/Remote发布回滚未验，Electron/RN为后续 |
| 25 | 前端、Monorepo与多端 | 部分落实 | `apps/web-shell;apps/web-workspace;apps/web-interview;packages` | Web构建通过；浏览器/Remote发布回滚未验，Electron/RN为后续 |
| 26 | 前端、Monorepo与多端 | 部分落实 | `apps/web-shell;apps/web-workspace;apps/web-interview;packages` | Web构建通过；浏览器/Remote发布回滚未验，Electron/RN为后续 |
| 27 | Go、BFF与基础设施 | 部分落实 | `server/internal/bootstrap;server/internal/platform/mysql;server/internal/platform/cache` | MySQL/Redis/Rabbit真实运行；旧核心整表hydrate+锁仍过渡层 |
| 28 | Go、BFF与基础设施 | 部分落实 | `server/internal/bootstrap;server/internal/platform/mysql;server/internal/platform/cache` | MySQL/Redis/Rabbit真实运行；旧核心整表hydrate+锁仍过渡层 |
| 29 | Agent、RAG、Memory与模型工程 | 部分落实 | `apps/bff/src;server/internal/modules/retrieval;server/internal/modules/memory` | 受限意图及Plan/Question/Training/Review授权证据包接入并复核；生产 `SearchTx` 对MySQL FULLTEXT、受限LIKE和本地稀疏词项向量做RRF并通过真实MySQL集成断言；神经Embedding、语义质量基线及真实人工模型质量仍未验 |
| 30 | Agent、RAG、Memory与模型工程 | 部分落实 | `apps/bff/src;server/internal/modules/retrieval;server/internal/modules/memory` | 受限意图及Plan/Question/Training/Review授权证据包接入并复核；生产 `SearchTx` 对MySQL FULLTEXT、受限LIKE和本地稀疏词项向量做RRF并通过真实MySQL集成断言；神经Embedding、语义质量基线及真实人工模型质量仍未验 |
| 31 | 架构与部署边界 | 部分落实 | `deploy;server/cmd/api;server/cmd/judge-gateway` | 单业务Go+BFF，私有MySQL FileStore已接；对象存储、真实沙箱、公开部署未验 |
| 32 | 架构与部署边界 | 部分落实 | `server/internal/modules/documentfile;server/internal/bootstrap;contracts` | FileStore模块/17迁移与Go事实边界；云对象存储、公开部署与核心仓储拆分仍未完成 |
| 33 | 架构与部署边界 | 部分落实 | `contracts;server/internal/modules/documentfile;docs/api-route-inventory.md` | API契约145 operations/122 paths；OpenAPI结构/source gate通过，自动客户端生成/语义lint/全接口HTTP未验 |
| 34 | 数据模型与状态机 | 实现并有局部测试 | `server/migrations;server/internal/platform/mysql;server/internal/app` | 版本/FK/唯一/事务已用MySQL验证；核心仓储分解待做 |
| 35 | 数据模型与状态机 | 实现并有局部测试 | `server/migrations;server/internal/platform/mysql;server/internal/app` | 版本/FK/唯一/事务已用MySQL验证；核心仓储分解待做 |
| 36 | 接口、SSE和异步任务 | 部分落实 | `contracts;apps/bff/src/server.ts;packages/stream-client` | 本地provider fixture发出协议片段形成题目delta，暂态/reset清稿，持久化后question/citation/done；非持久事件重放 |
| 37 | 接口、SSE和异步任务 | 部分落实 | `apps/bff/src/server.ts;apps/bff/src/question-stream.ts;packages/stream-client` | 上游增量仅题目字段，不送内部推理/其他JSON；done仅已保存；无跨连接逐token续传，浏览器断线时序未验 |
| 38 | 安全、隐私与运维 | 部分落实 | `server/internal/app/account_deletion.go;server/internal/modules/memory;server/internal/platform/telemetry` | 删源/删面试/删号已实现并测；隔离MySQL备份恢复dry-run/apply与47表行数校验已通过；30天备份保留清理仅有默认dry-run和显式apply工具，无调度、加密或删除回放；生产SLA和跨服务遥测未验 |
| 39 | 安全、隐私与运维 | 部分落实 | `server/internal/app/account_deletion.go;server/internal/modules/memory;server/internal/platform/telemetry` | 删源/删面试/删号已实现并测；隔离MySQL备份恢复dry-run/apply与47表行数校验已通过；30天备份保留清理仅有默认dry-run和显式apply工具，无调度、加密或删除回放；生产SLA和跨服务遥测未验 |
| 40 | 测试与质量评估 | 部分落实 | `docs/verification.md;docs/go-test-v1-final-full-20261115.jsonl;docs/go-test-final-recheck-clean-20261115.jsonl` | Node39与Go150项实际测试全部通过；Judge静态预检16/16通过但Docker缺失、blocked_external；BYOK BFF13组/13次fixture调用仅工程/fixture证据；邮箱接口有单元/HTTP测试但SMTP未配置；无真实模型20人工案例/检索对比/安全Judge结论，隔离备份恢复演练不等于生产灾难恢复 |
| 41 | 一到四代路线 | 范围核对 | `docs/requirements-matrix.md` | 二代Electron、三代RN、四代语音/按需拆分不作为初代已实现 |
| 42 | 验收、试点与门槛 | 未完整通过 | `docs/acceptance-checklist.md` | T01-T30逐项保留未达项；公开试点门槛未全部满足 |
| 43 | 验收、试点与门槛 | 未完整通过 | `docs/acceptance-checklist.md` | T01-T30逐项保留未达项；公开试点门槛未全部满足 |
| 44 | 图板规则与页面状态 | 阅读完成/交互未验 | `docs/visual-review.md;apps` | 概念样例非事实；类型/构建不证明视觉和可访问性 |
| 45 | 图板规则与页面状态 | 阅读完成/交互未验 | `docs/visual-review.md;apps` | 概念样例非事实；类型/构建不证明视觉和可访问性 |
| 46 | 参考资料与评审记录 | 需求输入 | `docs/requirements-matrix.md` | 不将文档中的下一步等文字当抓取/部署/联系人的授权 |
| 47 | 参考资料与评审记录 | 需求输入 | `docs/requirements-matrix.md` | 不将文档中的下一步等文字当抓取/部署/联系人的授权 |
| 48 | U01账号与告知 | 部分落实 | `apps/web-shell;server/internal/app/account.go` | 注册登录退出真实；自持一次性恢复码已配，SMTP邮箱验证/密码重置接口已接入但本机未配置SMTP，真实投递未验，遗失恢复码无法自助找回 |
| 49 | U02工作台 | 实现/浏览器未验 | `apps/web-workspace/src/pages` | 使用本人真实数据和空态；无用户量样例 |
| 50 | U03资料与分析 | 实现/浏览器未验 | `apps/web-workspace/src/pages/Resumes.tsx` | 原始文件与修正文/确认分离，私有附件授权下载/不可变；无OCR/对象存储/分片续传，浏览器未验 |
| 51 | U04目标岗位 | 实现/浏览器未验 | `apps/web-workspace/src/pages/Jobs.tsx` | AI提案需本次授权及人工确认，真实模型质量未验 |
| 52 | U05面试计划 | 实现/浏览器未验 | `apps/web-interview/src/pages/Setup.tsx` | 原slots与权重确认；无JD/简历可通用练习 |
| 53 | U06问答 | 实现/浏览器未验 | `apps/web-interview/src/pages/Room.tsx` | 稳定回答、受限意图待确认、真实题目增量/失败清稿有协议fixture；不证明浏览器交互或真实语义质量 |
| 54 | U07-U08编程与状态 | 部分落实 | `apps/web-interview/src;server/internal/modules/coding` | 代码快照/attempt真实，Judge隔离未配 |
| 55 | U07-U08编程与状态 | 部分落实 | `apps/web-interview/src;server/internal/modules/coding` | 代码快照/attempt真实，Judge隔离未配 |
| 56 | U09-U10报告与逐题 | 实现/浏览器未验 | `apps/web-workspace/src/pages/History.tsx` | 缺组不出完整分，参考分非录取结论 |
| 57 | U09-U10报告与逐题 | 实现/浏览器未验 | `apps/web-workspace/src/pages/History.tsx` | 缺组不出完整分，参考分非录取结论 |
| 58 | U11共练 | 实现/浏览器未验 | `server/internal/modules/practice;apps/web-workspace/src/pages` | 容量不自动占组织者；已有报名扩容显式确认、截止前FIFO递补与事务通知已测；私人反馈与共享独立 |
| 59 | U12复习通知 | 实现/浏览器未验 | `server/internal/platform/outbox;apps/web-workspace/src/pages` | 真实MQ幂等通知；建议需确认 |
| 60 | U13隐私设置 | 部分落实 | `server/internal/app/account_deletion.go;server/internal/modules/memory` | 来源追踪/撤回/删号已测，隔离备份恢复已演练；生产保留期、撤回回放与灾难恢复治理仍未验 |
| 61 | U14异常与空态 | 实现/浏览器未验 | `apps;server/internal/app` | 未配模型/Judge真实失败，禁止虚假分数 |
| 62 | A01-A05来源导入审核检索 | 实现并有局部测试 | `server/internal/modules/knowledge;server/internal/modules/admin;apps/web-console` | 授权证据接Plan/Question/Training/Review，撤回即排除并拒旧包；生产MySQL FULLTEXT/LIKE/稀疏向量候选RRF融合已有真实MySQL集成断言；神经Embedding、语义召回基线和浏览器验收未完成 |
| 63 | A01-A05来源导入审核检索 | 实现并有局部测试 | `server/internal/modules/knowledge;server/internal/modules/admin;apps/web-console` | 授权证据接Plan/Question/Training/Review，撤回即排除并拒旧包；生产MySQL FULLTEXT/LIKE/稀疏向量候选RRF融合已有真实MySQL集成断言；神经Embedding、语义召回基线和浏览器验收未完成 |
| 64 | A01-A05来源导入审核检索 | 实现并有局部测试 | `server/internal/modules/knowledge;server/internal/modules/admin;apps/web-console` | 授权证据接Plan/Question/Training/Review，撤回即排除并拒旧包；生产MySQL FULLTEXT/LIKE/稀疏向量候选RRF融合已有真实MySQL集成断言；神经Embedding、语义召回基线和浏览器验收未完成 |
| 65 | A01-A05来源导入审核检索 | 实现并有局部测试 | `server/internal/modules/knowledge;server/internal/modules/admin;apps/web-console` | 授权证据接Plan/Question/Training/Review，撤回即排除并拒旧包；生产MySQL FULLTEXT/LIKE/稀疏向量候选RRF融合已有真实MySQL集成断言；神经Embedding、语义召回基线和浏览器验收未完成 |
| 66 | A01-A05来源导入审核检索 | 实现并有局部测试 | `server/internal/modules/knowledge;server/internal/modules/admin;apps/web-console` | 授权证据接Plan/Question/Training/Review，撤回即排除并拒旧包；生产MySQL FULLTEXT/LIKE/稀疏向量候选RRF融合已有真实MySQL集成断言；神经Embedding、语义召回基线和浏览器验收未完成 |
| 67 | A06算法题治理 | 部分落实 | `server/internal/modules/catalog;server/internal/modules/codingprotocol;server/internal/judgegateway` | 三个原创固定协议及`problems[]`主题/难度元数据已注册；按同账号最近5场排除的确定性选题和冻结fallback已接入；Hot100/任意新驱动/隐藏集编辑器与真实安全Judge仍未交付 |
| 68 | A07模板评分规则 | 实现并有局部测试 | `server/internal/modules/catalog` | 发布head与冻结真实生效；历史版本不静默重算 |
| 69 | A08模型配置运行 | 部分落实 | `server/internal/modules/modelregistry;apps/web-console` | 每用户BYOK设置OpenAI/DeepSeek/百炼与模型/Key，GET只回脱敏提示；无全局Key fallback；真实供应商权限、余额、成本与质量未验 |
| 70 | A09角色审计隐私 | 部分落实 | `server/internal/modules/admin` | capability/撤回/清理实测；清理失败码可查且授权后可重试；后台九类长列表已分页；审计保留策略与生产恢复演练未验 |
| 71 | X01-X05后续设计 | 后续范围 | `docs/visual-review.md` | Electron/RN/语音/微服务未实现，不缩减初代P0 |
| 72 | X01-X05后续设计 | 后续范围 | `docs/visual-review.md` | Electron/RN/语音/微服务未实现，不缩减初代P0 |
| 73 | X01-X05后续设计 | 后续范围 | `docs/visual-review.md` | Electron/RN/语音/微服务未实现，不缩减初代P0 |
| 74 | X01-X05后续设计 | 后续范围 | `docs/visual-review.md` | Electron/RN/语音/微服务未实现，不缩减初代P0 |
| 75 | X01-X05后续设计 | 后续范围 | `docs/visual-review.md` | Electron/RN/语音/微服务未实现，不缩减初代P0 |

## 一代最终验收结论

尚未全部通过。当前已从无后端切片推进为真实MySQL/Redis/RabbitMQ架构和主要业务链路，并实现自持30天一次性恢复码。仍未完成或未验收的初代要求包括：真实安全Judge/可信测试题库、神经Embedding/语义检索质量基线、真实自然语言分类质量、跨连接逐token续传、SMTP真实邮件投递或受控邀请恢复、云对象存储/分片上传与完整资料处理队列、真实模型人工案例/成本/检索与Agent对比、浏览器交互/Remote独立发布、生产备份恢复与保留期治理、跨服务可观测性、契约生成与兼容验证。生产MySQL FULLTEXT/LIKE/本地稀疏词项向量候选RRF已接入并有真实MySQL三来源集成断言；稀疏向量编码字符n-gram和标识符，不代表语义Embedding或质量基线通过。隔离MySQL备份恢复的dry-run/apply和47表/行数/探针一致性已通过，但不等于生产灾难恢复权限、删除回放或保留期治理已通过。恢复码遗失无法自助找回；Agent公共证据依赖、受限意图协议、顶层题干增量和私有MySQL原件FileStore已有局部实现与fixture/HTTP证据，不能被这些未完成项概括抹掉。

已实现的固定规则/引用/评分/幂等/删除由确定性测试采信；自由文本的事实性、澄清是否泄题及复盘质量仍须真实模型人工复核。未配置真实模型和Judge时保留真实失败，不把fixture结果展示成产品能力。详细逐项验收见 acceptance-checklist.md，实际执行证据见 verification.md。
