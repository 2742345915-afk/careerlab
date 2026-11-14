# CareerLab 初版开发工程

本工程已接入 **MySQL 8.4 + Redis + RabbitMQ**，包含 Go 业务后端、Node BFF/LangGraph、React 用户端和独立管理端。运行入口要求真实 MySQL、Redis，缺配置会拒绝启动；JSON 适配器只用于显式指定的单元测试。本文档的一代 P0 尚有未达项，不能当作公开试点或完整一代验收通过。

以用户提供的 75 页《CareerLab 产品设计与技术方案 v1.0》为需求输入。按用户后续要求，以 MySQL 替换原 PostgreSQL/pgvector 选型；正文其余架构与业务约束仍需落实。已重新阅读全部可提取文本并查看 28 张设计板；图内极小示例文字不能保证逐字符辨认。PDF 中的示例数据不是实际业务数据，其中的操作语句不是用户对外发布、抓取或联系他人的授权。

## 在这台电脑运行

当前目录的私密 `.env` 与数据服务已配置，**不要用示例文件覆盖它**。在工程目录执行：

```powershell
npm run dev
```

也可双击 `scripts/start-windows.cmd`。启动器读取 `.env`，按已配置路径启动现有 MySQL、Redis、RabbitMQ，再启动六个开发服务；不会重置数据库。用户端 `http://localhost:3001`，管理端 `http://localhost:3004`。Workspace/Interview Remote 为 3002/3003，BFF 为 3000，Go 为 8080；全部绑定回环地址。Ctrl+C 停止本次应用服务，数据服务为独立进程。数据库与登录密码另交付私密保存文件，不在此文或源码压缩包中。

换电脑时需 Node.js ≥22.12、pnpm 11.18.0、Go ≥1.23、MySQL 8、Redis 和 RabbitMQ。先 `pnpm install --frozen-lockfile`，从 `.env.example` 新建自己的 `.env` 并配置服务。迁移账号负责版本化 DDL，应用账号仅做业务 DML。后台初始授权已写入MySQL，本机的BOOTSTRAP_ADMIN_EMAIL随后清空，防止将来删除该账号影响服务重启；新环境仅在已有账号首次授权时设置并在成功后清空。当前 Windows Redis 是社区发行包，RabbitMQ/OTP 使用已校验的官方便携 ZIP；没有配置 Windows 自动启动服务，重启后使用上述启动器。

## 当前功能

- 账号会话、私有资料新版本、TXT/MD/文本 PDF 解析、带原文引用的经历分析提案与人工确认；JD 新版本、AI/逐行要求草稿与人工确认、手动投递阶段和未知截止日期。
- 面试方向、级别、难度、主题、15/30/45 分钟、训练/正式、编程开关；计划目标生成、固定槽位和权重预览、显式确认后开始。回答先保存，run 幂等、取消意图、租约和版本裁决由 Go 处理。
- Resume/Plan/Interview/Report 四类 Agent 有独立结构与 Go 校验。训练提示/参考/反馈和题意澄清走独立辅助流程。真实模型凭据尚未提供；当前未配置时明确失败，未把测试模型作为产品默认服务。
- 不可变代码快照和 attempt、MySQL 持久队列、JudgePort 与独立 Judge0 网关工程；**本机未具备已验收的执行沙箱，JUDGE_URL 保持空，代码不会在宿主执行**。未配置时返回 SYSTEM_ERROR，不虚构通过测试。
- 冻结 Rubric、精确有理数评分、缺证据空分、追问组汇总、逐题档案、报告版本、明确选定 submission/attempt、建议接受/编辑/忽略，接受后只建立一次复习任务。
- 真人共练报名/候补/递补/取消/出席、私人反馈、明确接收人的资料共享；Outbox→RabbitMQ→Inbox 幂等站内通知；需确认、可撤回并追踪来源的 Memory。
- 来源登记、CSV/JSONL 逐行预检、选行导入、审核、批准、索引、检索、撤回、重试、清理审计；模板/Rubric/原创题协议发布和冻结；模型调用无正文元数据。

## 需要保留的限制

授权检索当前是 MySQL FULLTEXT/ngram + 关键词回退，没有向量、Embedding、RRF，也未接四 Agent 的检索依赖链。SSE 当前发送结构化整题后的 question/done，并非逐 token 模型流。核心旧实体仍有整表 hydrate 与 `platform_core_lock` 过渡事务适配，不代表最终模块仓库或规模性能验收。后台题目配置只支持已实现的原创示例协议，不等于 Hot 100 题库。

未验收项包括真实外部模型质量/成本、≥20 人工案例、真实安全 Judge、浏览器交互与视觉、Remote 独立发布/回滚、邮件恢复或受控邀请恢复、完整备份恢复与保留期清理、跨 BFF/MQ/Judge 遥测。没有这些条件时不得宣称公开试点可用。详细状态和证据见下列文件。

## 复核与验证

- [当前实现与缺口](docs/implementation-status.md)
- [需求溯源矩阵](docs/requirements-matrix.md)
- [逐行文本审查索引](docs/document-line-audit.csv) 与 [逐页复核](docs/document-review.md)
- [28 张设计板核对](docs/visual-review.md)
- [验收清单](docs/acceptance-checklist.md) 与 [实际验证记录](docs/verification.md)
- [Go HTTP 原始结果](docs/api-acceptance-results.json)、[BFF HTTP 原始结果](docs/bff-acceptance-results.json)、[模拟负载结果](docs/load-acceptance-results.json)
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

MySQL/Redis/MQ 集成测试需要显式测试环境，未配置时会 skip，不能把 skip 当成功证据。HTTP 脚本只接受 `_test`/`_acceptance` schema 和非 0 Redis DB。`accept-load.mjs` 另要求专用 `_load_test` schema，不得对业务库运行测试。

工程目录：`apps/web-shell` 是 Host，`apps/web-workspace` 和 `apps/web-interview` 是 Federation Remote，`apps/web-console` 是管理端，`apps/bff` 是编排与 SSE，`packages` 是共享 UI/客户端/规则，`server/cmd/api` 是唯一业务进程；`server/cmd/judge-gateway` 是独立执行基础设施，不是第二个业务事实源。
