# 当前实现覆盖与一代未达项

核对：2026-11-14。以75页PDF正文、28板与当前源码/实际测试为依据；用户后续的MySQL+Redis要求覆盖原PG选型。当前已交付本机可启动的主要业务工程，**一代P0尚未全部验收通过**。不能以构建成功、测试provider、源码中的接口或本机端口就绪代替真实模型、浏览器、安全判题和公开试点。

| 范围 | 当前实际实现与证据 | 仍欠缺或未验证 |
|---|---|---|
| 工程与前端 | pnpm/Turborepo、React/TS、Federation Host+2 Remote、独立Console、共享UI/API/流/规则；8项类型/构建任务通过 | 浏览器视觉、键盘可访问、Remote故障隔离/独立发布/回滚未验 |
| 后端事实源 | 唯一Go cmd/api + Gin组装；真实MySQL8.4，8组版本化迁移、sqlc；独立应用/迁移/测试账号；缺MySQL/Redis拒绝启动 | 旧核心Data callback仍整表hydrate+core锁；尚未完全分解为模块窄仓库；不能声称规模扩展完成 |
| 数据基础设施 | Redis认证、原子每日额度+账号lease，昂贵模型故障关闭；RabbitMQ回环、独立业务/测试vhost，真实Outbox确认发布/Inbox幂等通知 | 无生产HA/持久Redis配置；本机由隐藏普通进程运行，非Windows自动启动服务 |
| 账号 | PBKDF2/哈希session、注册登录退出、Cookie/Origin；当前密码+DELETE确认删除账号，撤全部session和个人内容；同事务/回滚/他人保留/迟到写实测 | 无SMTP验证恢复、邀请及受控恢复流程；仅本机开发，不是公开账号服务 |
| 资料 | TXT/MD/文本PDF服务端提取；10MiB/50页/5万字；独立子进程2并发、15s和堆限制；新版本/原文对照/模型授权；AI提案精确quote+hash、人工确认声明 | 无OCR/加密PDF支持，失败明确；无对象FileStore/断点上传与完整文档处理队列；真实提取质量未验 |
| 岗位 | 不可变JD版本、手动阶段与版本冲突、可空截止日期、来源URL不采集；逐行或AI草稿引用原文后人工确认；单次模型授权 | 真实JD提取质量未验；岗位没有独立复杂授权/归档生命周期 |
| 计划 | 方向/级别/难度/主题/模式/时长/题量/编程开关；Plan Agent仅定制固定slots目标；Go固定权重与版本，显式确认才能start | 缺真实不同简历的人工对照与自然语言模糊意图分类基线 |
| 动态问答 | 稳定回答先保存，requestId/expectedVersion、账号/会话唯一run、取消意图、租约、旧结果拒绝、固定题组与追问2次预算 | 自然语言自由输入仍以ANSWER处理，按钮/枚举优先；自动意图分类未完成；真实质量未验 |
| 辅助 | TRAINING HINT/REFERENCE/FEEDBACK；正式允许CLARIFY，输入仅题干、每题3次、不写原答或推进题目；正式拒绝其他辅助 | 澄清自由文本不泄题由prompt约束，未有真实模型人工安全案例；不能保证语义不泄露 |
| 四Agent/BFF | Resume/Plan/Interview/Report独立有界LangGraph结构、一次schema修正、Go回验；另JD/辅助；共享Redis预算lease、超时/断开取消；无正文metadata | 未接真实模型key；metadata未知cost/usage保持null；完整成本/token预算与供应商条款未验 |
| 检索/Memory | 当前授权、用途、同版本索引就绪、撤权即时排除；MySQL FULLTEXT/ngram+关键词回退；Memory偏好/历史需确认，有来源/撤回/删除追踪 | 无Embedding/向量/RRF与召回基线；授权公共检索尚未接入Agent依赖追踪；Memory不作评分证据 |
| 编程 | 原创固定Go/JS协议、不可变submission、独立attempt、样例/正式分离、明确选择attempt；MySQL有界持久调度、私密token恢复、跨进程晚结果裁决 | 只有一个原创注册协议，不是Hot100；无真实安全Judge/候选代码执行；缺部署条件，JUDGE_URL保持空，SYSTEM_ERROR不扣代码分 |
| Judge工程 | 独立Judge0 HTTP gateway、固定驱动/比较/聚合、Redis持久token、禁网/资源请求字段；HTTPfixture/真实Redis恢复测试与编译通过 | 本机无Docker/WSL发行版/Hypervisor，未跑容器与隔离；4KiB输出/Go编译阶段分离等须真实安全验收 |
| 评分/报告 | 冻结Rubric/slots、math/big.Rat精确公式、最终舍入、缺必要组null、不临时归一；group汇总、逐题原答/参考条件/替代、版本化报告、固定代码与attempt | 模型维度打分仍需人工质量验证；执行未就绪不出可信完整分；无成绩/录取效果声明 |
| 复习 | 建议accept/edit/ignore，确认只产1任务，用户编辑/完成/删除；可带来源到新练习 | 部分复练主题/报告导出体验与浏览器未验 |
| 共练/通知 | 草稿/发布、容量/截止、100末席竞争1确认99候补、取消递补/出席；私人反馈、明确recipient共享；真实MQ通知幂等 | 无浏览器/实际同学试点；未配置外部邮件提醒，不声称已联系参与者 |
| 后台 | 来源登记、CSV/JSONL逐行预检、部分导入/重试、审核批准索引/撤回清理审计；capabilities不授权私人全文；模板/Rubric发布冻结真实影响业务；模型metadata展示 | 复杂采集连接器未启用，许可未获得不抓取；A06不支持任意算法驱动；生产审计/任务规模和保留策略未验 |
| 删除 | 源删除遮蔽派生、保留独立原答；Memory撤来源；面试删除清题答/辅助/代码/报告/分享/待办，账号删除匿名墓碑与跨模块同事务清理；读/送模/晚写屏障 | 在线事务不清除用户已导出副本/外部模型保留；24h全派生清理SLA、日志14天、备份30天及恢复回放未完整落地 |
| 契约/遥测 | 运行时TS/Zod/Go校验、错误code、实际路由清单和OpenAPI更新；Go OTel无正文元数据、模型耗时/usage | 未完成从OpenAPI生成所有客户端/兼容门禁、统一分页；BFF/MQ/Judge全链路trace/pprof资源观测未验 |
| 负载 | 专用MySQL_load_test+Redis14，20客户端至少循环5分钟（含收尾记录308.641秒）、580次模拟生成无失败；普通P95 186ms/P99 264ms，所有run已终止、子进程停止 | 固定10s provider替身，非真实token流/公网容量；未覆盖pprof内存/协程/连接长期回收、完整队列故障面 |
| 后续端 | 明确保留Electron/RN/语音/按需服务拆分在后续代 | 不把图板当已实现；不是缩减初代P0 |

完整需求保留在 requirements-matrix.md；T01–T30与V01–V21仍逐项标记，不删除未达项。document-line-audit.csv提供全部1322提取行的原文及实现/不足定位，document-review.md逐页复核；这些索引不等于自动验证通过。
