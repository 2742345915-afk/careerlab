# CareerLab 当前API路由清单

核对日期：2026-11-14。按Gin/Go ServeMux、Fastify BFF与独立Judge gateway的实际注册代码核对；不是PDF拟议接口。`public-api.openapi.yaml`包含所有下列Go/BFF具体路由及当前已整理的DTO字段，未完整表达全部业务不变量。`x-schema-status: partial`或`dto-fields`表示字段/必填/跨字段仍须以处理器校验为准；本次没有声称codegen、契约兼容或全部HTTP路径已验收。

API根为`/api/v1`。浏览器访问BFF同源代理；BFF转发Cookie，模型调用额外持服务端身份。修改请求受允许Origin/跨站检查；不接受JSON自报身份。对象归属错误通常返回404，版本/状态/幂等冲突409。JSON错误结构为`{"error":{"code":"...","message":"..."}}`，部分配额错误只有code。

每个接口的请求字段/示例与响应结构/示例见OpenAPI对应operation及schema。示例是结构占位，不代表可直接提交的业务数据；必须从真实前序响应获取ID、hash、版本和当前状态。未逐字段展开的响应明确使用PartialObject，不能生成严格客户端。

## Go与BFF具体接口

| 方法 | 路径（相对/api/v1） | 用途 | 身份/能力 | 请求JSON | 成功响应结构 | 实现位置 |
|---|---|---|---|---|---|---|
| DELETE | `/account` | 密码复核并删除本人账号及私人在线内容 | 用户Cookie | AccountDeleteInput | JSON对象/分支（见OpenAPI） | [server/internal/app/server.go:215](../server/internal/app/server.go#L215) |
| GET | `/admin/audit` | 无正文操作审计 | 用户Cookie + audit.read | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:284](../server/internal/modules/admin/handler.go#L284) |
| GET | `/admin/capabilities` | 当前后台能力 | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:57](../server/internal/modules/admin/handler.go#L57) |
| GET | `/admin/catalog` | 配置目录及当前heads | 用户Cookie + knowledge.read | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:73](../server/internal/modules/admin/handler.go#L73) |
| POST | `/admin/catalog` | 创建不可变配置草稿 | 用户Cookie + catalog.write | CatalogInput | CatalogVersion | [server/internal/modules/admin/handler.go:81](../server/internal/modules/admin/handler.go#L81) |
| POST | `/admin/catalog/reset` | 回到内置默认配置 | 用户Cookie + catalog.publish | CatalogResetInput | OK | [server/internal/modules/admin/handler.go:100](../server/internal/modules/admin/handler.go#L100) |
| POST | `/admin/catalog/{id}/activate` | 发布或回滚配置 | 用户Cookie + catalog.publish | CatalogActivateInput | CatalogVersion | [server/internal/modules/admin/handler.go:91](../server/internal/modules/admin/handler.go#L91) |
| POST | `/admin/catalog/{id}/validate` | 校验支持的配置协议 | 用户Cookie + catalog.write | 无 | CatalogVersion | [server/internal/modules/admin/handler.go:88](../server/internal/modules/admin/handler.go#L88) |
| GET | `/admin/cleanup-jobs` | 在线清理状态 | 用户Cookie + audit.read | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:249](../server/internal/modules/admin/handler.go#L249) |
| POST | `/admin/cleanup-jobs/{id}/retry` | 重试FAILED来源清理 | 用户Cookie + source.write | 无 | OK | [server/internal/modules/admin/handler.go:271](../server/internal/modules/admin/handler.go#L271) |
| GET | `/admin/grants` | 显式能力授权列表 | 用户Cookie + grant.write | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:302](../server/internal/modules/admin/handler.go#L302) |
| POST | `/admin/grants` | 授予/撤销后台能力 | 用户Cookie + grant.write | GrantInput | OK | [server/internal/modules/admin/handler.go:318](../server/internal/modules/admin/handler.go#L318) |
| GET | `/admin/imports` | 导入任务列表 | 用户Cookie + knowledge.import | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:168](../server/internal/modules/admin/handler.go#L168) |
| POST | `/admin/imports/preflight` | 服务端CSV/JSONL预检 | 用户Cookie + knowledge.import | ImportPreflightInput | KnowledgeImport | [server/internal/modules/admin/handler.go:158](../server/internal/modules/admin/handler.go#L158) |
| GET | `/admin/imports/{id}` | 导入逐行稳定回执 | 用户Cookie + knowledge.import | 无 | KnowledgeImport | [server/internal/modules/admin/handler.go:185](../server/internal/modules/admin/handler.go#L185) |
| POST | `/admin/imports/{id}/accept` | 仅接受所选有效行/重试失败行 | 用户Cookie + knowledge.import | ImportAcceptInput | KnowledgeImport | [server/internal/modules/admin/handler.go:188](../server/internal/modules/admin/handler.go#L188) |
| GET | `/admin/index-jobs` | 有界索引任务 | 用户Cookie + knowledge.read | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:232](../server/internal/modules/admin/handler.go#L232) |
| GET | `/admin/knowledge` | 内容版本列表 | 用户Cookie + knowledge.read | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/admin/handler.go:197](../server/internal/modules/admin/handler.go#L197) |
| GET | `/admin/knowledge/{id}` | 原文与当前审核/索引状态 | 用户Cookie + knowledge.read | 无 | KnowledgeVersion | [server/internal/modules/admin/handler.go:201](../server/internal/modules/admin/handler.go#L201) |
| PUT | `/admin/knowledge/{id}` | 编辑为新的当前DRAFT | 用户Cookie + knowledge.review | KnowledgeEditInput | KnowledgeVersion | [server/internal/modules/admin/handler.go:204](../server/internal/modules/admin/handler.go#L204) |
| POST | `/admin/knowledge/{id}/review` | 审核/批准/撤回/索引重试 | 用户Cookie + action-dependent | KnowledgeReviewInput | KnowledgeVersion | [server/internal/modules/admin/handler.go:214](../server/internal/modules/admin/handler.go#L214) |
| GET | `/admin/model-runs` | 无正文模型运行元数据 | 用户Cookie + audit.read | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/admin/handler.go:124](../server/internal/modules/admin/handler.go#L124) |
| GET | `/admin/overview` | 管理概览计数 | 用户Cookie + knowledge.read | 无 | PartialObject（待逐字段展开） | [server/internal/modules/admin/handler.go:113](../server/internal/modules/admin/handler.go#L113) |
| GET | `/admin/retrieval/search` | 管理用途检索调试 | 用户Cookie + knowledge.read | 无 | RetrievalResult | [server/internal/modules/admin/handler.go:277](../server/internal/modules/admin/handler.go#L277) |
| GET | `/admin/sources` | 来源及许可 | 用户Cookie + knowledge.read | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/admin/handler.go:128](../server/internal/modules/admin/handler.go#L128) |
| POST | `/admin/sources` | 登记来源许可 | 用户Cookie + source.write | KnowledgeSourceInput | KnowledgeSource | [server/internal/modules/admin/handler.go:132](../server/internal/modules/admin/handler.go#L132) |
| PUT | `/admin/sources/{id}` | 修改来源用途/有效期 | 用户Cookie + source.write | SourceEditInput | KnowledgeSource | [server/internal/modules/admin/handler.go:139](../server/internal/modules/admin/handler.go#L139) |
| POST | `/admin/sources/{id}/withdraw` | 撤回来源并安排清理 | 用户Cookie + source.write | ExpectedVersion | KnowledgeSource | [server/internal/modules/admin/handler.go:149](../server/internal/modules/admin/handler.go#L149) |
| POST | `/auth/login` | 登录并创建会话 | 公开 | Login | JSON对象/分支（见OpenAPI） | [server/internal/app/server.go:213](../server/internal/app/server.go#L213) |
| POST | `/auth/logout` | 撤销当前会话 | 用户Cookie | 无 | OK | [server/internal/app/server.go:214](../server/internal/app/server.go#L214) |
| POST | `/auth/register` | 注册并创建会话 | 公开 | Register | JSON对象/分支（见OpenAPI） | [server/internal/app/server.go:212](../server/internal/app/server.go#L212) |
| POST | `/files/extract` | BFF提取TXT/MD/文本PDF（不保存文件） | 用户Cookie | FileExtractInput | FileExtractResult | [apps/bff/src/server.ts:72](../apps/bff/src/server.ts#L72) |
| GET | `/health` | Go健康与配置能力 | 公开 | 无 | JSON对象/分支（见OpenAPI） | [server/internal/bootstrap/runtime.go:147](../server/internal/bootstrap/runtime.go#L147) |
| GET | `/internal/interviews/{id}/assessment-context` | 内部固定评价证据上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/assessment.go:109](../server/internal/app/assessment.go#L109) |
| POST | `/internal/interviews/{id}/assessments` | 内部校验并保存评估 | 用户Cookie + X-Service-Token（内部） | AssessmentInput | AssessmentRecord | [server/internal/app/assessment.go:138](../server/internal/app/assessment.go#L138) |
| POST | `/internal/interviews/{id}/assistance` | 内部保存辅助记录 | 用户Cookie + X-Service-Token（内部） | AssistanceCommit | PartialObject（待逐字段展开） | [server/internal/app/assistance.go:71](../server/internal/app/assistance.go#L71) |
| GET | `/internal/interviews/{id}/assistance-context` | 内部训练或最小澄清上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/assistance.go:34](../server/internal/app/assistance.go#L34) |
| GET | `/internal/interviews/{id}/context` | 内部当前run/资料/问题上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/interview.go:356](../server/internal/app/interview.go#L356) |
| POST | `/internal/interviews/{id}/plan` | 内部保存允许槽位的规划提案 | 用户Cookie + X-Service-Token（内部） | AppPlanProposal | JSON对象/分支（见OpenAPI） | [server/internal/app/plan_agent.go:64](../server/internal/app/plan_agent.go#L64) |
| GET | `/internal/interviews/{id}/plan-context` | 内部计划上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/plan_agent.go:51](../server/internal/app/plan_agent.go#L51) |
| POST | `/internal/jobs/{id}/analysis` | 内部校验并保存分析提案 | 用户Cookie + X-Service-Token（内部） | AppJobAnalysis | JSON对象/分支（见OpenAPI） | [server/internal/app/jobs.go:200](../server/internal/app/jobs.go#L200) |
| GET | `/internal/jobs/{id}/analysis-context` | 内部授权原文分析上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/jobs.go:193](../server/internal/app/jobs.go#L193) |
| GET | `/internal/model-context` | 内部当前授权确认Memory | 用户Cookie + X-Service-Token（内部） | 无 | JSON对象/分支（见OpenAPI） | [server/internal/bootstrap/runtime.go:146](../server/internal/bootstrap/runtime.go#L146) |
| POST | `/internal/model-lease` | 内部共享模型账号租约 | 用户Cookie + X-Service-Token（内部） | ModelLeaseInput | PartialObject（待逐字段展开） | [server/internal/bootstrap/runtime.go:179](../server/internal/bootstrap/runtime.go#L179) |
| POST | `/internal/model-runs` | 内部无正文模型元数据 | 用户Cookie + X-Service-Token（内部） | ModelregistryInput | JSON对象/分支（见OpenAPI） | [server/internal/modules/modelregistry/runs.go:140](../server/internal/modules/modelregistry/runs.go#L140) |
| POST | `/internal/quotas/model` | 内部共享每日模型配额 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/bootstrap/runtime.go:158](../server/internal/bootstrap/runtime.go#L158) |
| POST | `/internal/resumes/{id}/analysis` | 内部校验并保存分析提案 | 用户Cookie + X-Service-Token（内部） | ResumeAnalysis | JSON对象/分支（见OpenAPI） | [server/internal/app/resume_analysis.go:31](../server/internal/app/resume_analysis.go#L31) |
| GET | `/internal/resumes/{id}/analysis-context` | 内部授权原文分析上下文 | 用户Cookie + X-Service-Token（内部） | 无 | PartialObject（待逐字段展开） | [server/internal/app/resume_analysis.go:21](../server/internal/app/resume_analysis.go#L21) |
| GET | `/interviews` | 本人面试列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/interview.go:111](../server/internal/app/interview.go#L111) |
| POST | `/interviews` | 创建未确认的计划与固定配置快照 | 用户Cookie | InterviewInput | AppInterview | [server/internal/app/interview.go:130](../server/internal/app/interview.go#L130) |
| DELETE | `/interviews/{id}` | 删除面试及本场私人派生内容 | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/app/interview_deletion.go:11](../server/internal/app/interview_deletion.go#L11) |
| GET | `/interviews/{id}` | 读取正式持久化面试状态 | 用户Cookie | 无 | AppInterview | [server/internal/app/interview.go:122](../server/internal/app/interview.go#L122) |
| POST | `/interviews/{id}/assistance` | BFF训练提示/参考/反馈或受限澄清 | 用户Cookie | AssistanceInput | PartialObject（待逐字段展开） | [apps/bff/src/server.ts:106](../apps/bff/src/server.ts#L106) |
| PUT | `/interviews/{id}/complexity` | 保存本人Big-O解释 | 用户Cookie | ComplexityInput | AppInterview | [server/internal/app/coding.go:144](../server/internal/app/coding.go#L144) |
| POST | `/interviews/{id}/control` | 暂停/恢复/切训练/编程/结束/取消 | 用户Cookie | ControlInput | AppInterview | [server/internal/app/interview.go:355](../server/internal/app/interview.go#L355) |
| POST | `/interviews/{id}/generate` | BFF动态面试官SSE（整题结构输出） | 用户Cookie | GenerateInput | text/event-stream整题事件 | [apps/bff/src/server.ts:136](../apps/bff/src/server.ts#L136) |
| POST | `/interviews/{id}/plan/confirm` | 用户确认当前计划hash | 用户Cookie | PlanConfirmInput | AppInterview | [server/internal/app/plan_agent.go:118](../server/internal/app/plan_agent.go#L118) |
| POST | `/interviews/{id}/plan/generate` | BFF Plan Agent定制允许槽位目标 | 用户Cookie | AnalyzeRequest | JSON对象/分支（见OpenAPI） | [apps/bff/src/server.ts:97](../apps/bff/src/server.ts#L97) |
| POST | `/interviews/{id}/report` | 根据已保存评估与固定证据建立报告版本 | 用户Cookie | 无 | AppReport | [server/internal/app/interview.go:417](../server/internal/app/interview.go#L417) |
| POST | `/interviews/{id}/review` | BFF Report Agent评价并保存评估记录 | 用户Cookie | AnalyzeRequest | JSON对象/分支（见OpenAPI） | [apps/bff/src/server.ts:116](../apps/bff/src/server.ts#L116) |
| POST | `/interviews/{id}/runs/{runId}/failure` | 内部记录run失败 | 用户Cookie + X-Service-Token（内部） | RunFailureInput | PartialObject（待逐字段展开） | [server/internal/app/interview.go:392](../server/internal/app/interview.go#L392) |
| POST | `/interviews/{id}/runs/{runId}/result` | 内部原子裁决并提交模型题目 | 用户Cookie + X-Service-Token（内部） | RunDecision | PartialObject（待逐字段展开） | [server/internal/app/interview.go:391](../server/internal/app/interview.go#L391) |
| POST | `/interviews/{id}/start` | 确认计划后领取幂等生成run | 用户Cookie | RunRequest | RunResponse | [server/internal/app/interview.go:223](../server/internal/app/interview.go#L223) |
| GET | `/interviews/{id}/submissions` | 本人不可变代码与受限attempt列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/coding.go:65](../server/internal/app/coding.go#L65) |
| POST | `/interviews/{id}/submissions/{submissionId}` | 保存不可变提交或新attempt | 用户Cookie | SubmissionInput | AppSubmission | [server/internal/app/coding.go:78](../server/internal/app/coding.go#L78) |
| POST | `/interviews/{id}/turns` | 先保存回答再尝试领取下一run | 用户Cookie | TurnInput | JSON对象/分支（见OpenAPI） | [server/internal/app/interview.go:271](../server/internal/app/interview.go#L271) |
| GET | `/jobs` | 本人岗位版本列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/jobs.go:72](../server/internal/app/jobs.go#L72) |
| POST | `/jobs` | 创建岗位版本 | 用户Cookie | JobInput | AppJob | [server/internal/app/jobs.go:112](../server/internal/app/jobs.go#L112) |
| GET | `/jobs/{id}` | 本人岗位版本详情 | 用户Cookie | 无 | AppJob | [server/internal/app/jobs.go:82](../server/internal/app/jobs.go#L82) |
| POST | `/jobs/{id}/analyze` | BFF按本次明确授权分析JD | 用户Cookie | JobAnalyzeRequest | JSON对象/分支（见OpenAPI） | [apps/bff/src/server.ts:86](../apps/bff/src/server.ts#L86) |
| POST | `/jobs/{id}/requirements/confirm` | 人工确认绑定原句的JD要求 | 用户Cookie | JobRequirementsInput | AppJob | [server/internal/app/jobs.go:154](../server/internal/app/jobs.go#L154) |
| POST | `/jobs/{id}/requirements/propose` | 确定性JD逐行提案（不调用模型） | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/app/jobs.go:136](../server/internal/app/jobs.go#L136) |
| PATCH | `/jobs/{id}/status` | 人工更新投递阶段 | 用户Cookie | JobStatusInput | AppJob | [server/internal/app/jobs.go:114](../server/internal/app/jobs.go#L114) |
| POST | `/jobs/{id}/versions` | 创建新JD版本 | 用户Cookie | JobInput | AppJob | [server/internal/app/jobs.go:113](../server/internal/app/jobs.go#L113) |
| GET | `/knowledge/search` | 当前许可公共知识检索 | 用户Cookie；MODEL额外服务身份 | 无 | RetrievalResult | [server/internal/modules/retrieval/service.go:105](../server/internal/modules/retrieval/service.go#L105) |
| GET | `/me` | 当前会话账号 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/server.go:216](../server/internal/app/server.go#L216) |
| GET | `/memory` | 本人确认Memory列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/memory/handler.go:51](../server/internal/modules/memory/handler.go#L51) |
| POST | `/memory` | 建立本人确认Memory | 用户Cookie | MemoryInput | MemoryEntry | [server/internal/modules/memory/handler.go:61](../server/internal/modules/memory/handler.go#L61) |
| GET | `/memory/proposals` | 本人待确认Memory提案列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/memory/handler.go:55](../server/internal/modules/memory/handler.go#L55) |
| POST | `/memory/proposals` | 建立本人待确认Memory提案 | 用户Cookie | MemoryInput | MemoryEntry | [server/internal/modules/memory/handler.go:61](../server/internal/modules/memory/handler.go#L61) |
| GET | `/memory/summaries/{interviewId}` | 本人会话摘要 | 用户Cookie | 无 | MemorySummary | [server/internal/modules/memory/handler.go:96](../server/internal/modules/memory/handler.go#L96) |
| PUT | `/memory/summaries/{interviewId}` | 保存绑定turn/版本的会话摘要 | 用户Cookie | MemorySummaryInput | MemorySummary | [server/internal/modules/memory/handler.go:89](../server/internal/modules/memory/handler.go#L89) |
| GET | `/memory/{id}` | 本人Memory记录 | 用户Cookie | 无 | MemoryEntry | [server/internal/modules/memory/handler.go:69](../server/internal/modules/memory/handler.go#L69) |
| PUT | `/memory/{id}` | 更新本人确认Memory | 用户Cookie | MemoryInput | MemoryEntry | [server/internal/modules/memory/handler.go:72](../server/internal/modules/memory/handler.go#L72) |
| POST | `/memory/{id}/accept` | 本人Memory状态转换：accept | 用户Cookie | MemoryCommand | MemoryEntry | [server/internal/modules/memory/handler.go:81](../server/internal/modules/memory/handler.go#L81) |
| POST | `/memory/{id}/delete` | 本人Memory状态转换：delete | 用户Cookie | MemoryCommand | MemoryEntry | [server/internal/modules/memory/handler.go:81](../server/internal/modules/memory/handler.go#L81) |
| POST | `/memory/{id}/reject` | 本人Memory状态转换：reject | 用户Cookie | MemoryCommand | MemoryEntry | [server/internal/modules/memory/handler.go:81](../server/internal/modules/memory/handler.go#L81) |
| GET | `/notifications` | 本人站内通知（最多100） | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/notification/handler.go:44](../server/internal/modules/notification/handler.go#L44) |
| POST | `/notifications/read-all` | 本人所有通知标已读 | 用户Cookie | 无 | OK | [server/internal/modules/notification/handler.go:90](../server/internal/modules/notification/handler.go#L90) |
| POST | `/notifications/{id}/read` | 本人通知标已读 | 用户Cookie | 无 | OK | [server/internal/modules/notification/handler.go:66](../server/internal/modules/notification/handler.go#L66) |
| GET | `/practices` | 可见共练列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/practice/handler.go:66](../server/internal/modules/practice/handler.go#L66) |
| POST | `/practices` | 创建共练草稿 | 用户Cookie | PracticeCreateInput | PracticeSession | [server/internal/modules/practice/handler.go:70](../server/internal/modules/practice/handler.go#L70) |
| GET | `/practices/{id}` | 共练及本人报名 | 用户Cookie | 无 | PracticeSession | [server/internal/modules/practice/handler.go:77](../server/internal/modules/practice/handler.go#L77) |
| PUT | `/practices/{id}` | 组织者变更共练 | 用户Cookie | PracticeUpdateInput | PracticeSession | [server/internal/modules/practice/handler.go:80](../server/internal/modules/practice/handler.go#L80) |
| POST | `/practices/{id}/attendance` | 组织者登记出席 | 用户Cookie | PracticeAttendanceInput | PracticeRegistration | [server/internal/modules/practice/handler.go:105](../server/internal/modules/practice/handler.go#L105) |
| POST | `/practices/{id}/cancel` | 取消共练并撤共享 | 用户Cookie | PracticeCommand | PracticeSession | [server/internal/modules/practice/handler.go:90](../server/internal/modules/practice/handler.go#L90) |
| POST | `/practices/{id}/cancel-registration` | 取消本人报名并事务递补 | 用户Cookie | PracticeCommand | PracticeRegistration | [server/internal/modules/practice/handler.go:90](../server/internal/modules/practice/handler.go#L90) |
| GET | `/practices/{id}/feedback` | 本人作为作者或候选人的反馈 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/practice/handler.go:116](../server/internal/modules/practice/handler.go#L116) |
| PUT | `/practices/{id}/feedback` | 保存本人反馈草稿 | 用户Cookie | PracticeFeedbackInput | PracticeFeedback | [server/internal/modules/practice/handler.go:120](../server/internal/modules/practice/handler.go#L120) |
| POST | `/practices/{id}/feedback/{feedbackId}/submit` | 作者提交反馈 | 用户Cookie | PracticeCommand | PracticeFeedback | [server/internal/modules/practice/handler.go:129](../server/internal/modules/practice/handler.go#L129) |
| POST | `/practices/{id}/feedback/{feedbackId}/withdraw` | 作者撤回反馈 | 用户Cookie | PracticeCommand | PracticeFeedback | [server/internal/modules/practice/handler.go:129](../server/internal/modules/practice/handler.go#L129) |
| POST | `/practices/{id}/finish` | 组织者结束共练并撤共享 | 用户Cookie | PracticeCommand | PracticeSession | [server/internal/modules/practice/handler.go:90](../server/internal/modules/practice/handler.go#L90) |
| GET | `/practices/{id}/participants` | 授权参与者名单 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/practice/handler.go:112](../server/internal/modules/practice/handler.go#L112) |
| POST | `/practices/{id}/publish` | 发布共练 | 用户Cookie | PracticeCommand | PracticeSession | [server/internal/modules/practice/handler.go:90](../server/internal/modules/practice/handler.go#L90) |
| POST | `/practices/{id}/register` | 报名/同意候补递补 | 用户Cookie | PracticeCommand | PracticeRegistration | [server/internal/modules/practice/handler.go:90](../server/internal/modules/practice/handler.go#L90) |
| POST | `/practices/{id}/reopen` | 确认重新开放报名 | 用户Cookie | PracticeReopenInput | PracticeSession | [server/internal/modules/practice/handler.go:98](../server/internal/modules/practice/handler.go#L98) |
| GET | `/practices/{id}/shares` | 可见场次共享元数据 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/modules/practice/handler.go:137](../server/internal/modules/practice/handler.go#L137) |
| POST | `/practices/{id}/shares` | 逐版本/指定接收者确认共享 | 用户Cookie | PracticeShareInput | PracticeShare | [server/internal/modules/practice/handler.go:141](../server/internal/modules/practice/handler.go#L141) |
| GET | `/practices/{id}/shares/{shareId}/content` | 读取前实时校验共享授权 | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/modules/practice/handler.go:155](../server/internal/modules/practice/handler.go#L155) |
| POST | `/practices/{id}/shares/{shareId}/revoke` | 本人撤共享 | 用户Cookie | PracticeCommand | PracticeShare | [server/internal/modules/practice/handler.go:148](../server/internal/modules/practice/handler.go#L148) |
| GET | `/problems/{id}` | 读取固定公开题面/语言模板/样例 | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/app/coding.go:35](../server/internal/app/coding.go#L35) |
| GET | `/reports` | 本人报告版本列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/interview.go:418](../server/internal/app/interview.go#L418) |
| GET | `/reports/{id}` | 本人报告及档案 | 用户Cookie | 无 | AppReport | [server/internal/app/assessment.go:192](../server/internal/app/assessment.go#L192) |
| POST | `/reports/{id}/suggestions/{suggestionId}` | 接受/忽略报告建议草稿 | 用户Cookie | SuggestionInput | PartialObject（待逐字段展开） | [server/internal/app/assessment.go:199](../server/internal/app/assessment.go#L199) |
| GET | `/resumes` | 本人资料版本列表 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/resources.go:13](../server/internal/app/resources.go#L13) |
| POST | `/resumes` | 保存资料新版本 | 用户Cookie | ResumeInput | AppResume | [server/internal/app/resources.go:23](../server/internal/app/resources.go#L23) |
| DELETE | `/resumes/{id}` | 删除源资料并即时停用派生 | 用户Cookie | 无 | PartialObject（待逐字段展开） | [server/internal/app/resources.go:90](../server/internal/app/resources.go#L90) |
| GET | `/resumes/{id}` | 本人资料原文与分析提案 | 用户Cookie | 无 | AppResume | [server/internal/app/resume_analysis.go:18](../server/internal/app/resume_analysis.go#L18) |
| POST | `/resumes/{id}/analyze` | BFF Resume Agent生成待确认提案 | 用户Cookie | AnalyzeRequest | JSON对象/分支（见OpenAPI） | [apps/bff/src/server.ts:77](../apps/bff/src/server.ts#L77) |
| POST | `/resumes/{id}/confirm` | 人工确认经历声明 | 用户Cookie | Claims | AppResume | [server/internal/app/resources.go:62](../server/internal/app/resources.go#L62) |
| POST | `/resumes/{id}/consent` | 修改资料模型处理授权 | 用户Cookie | 见OpenAPI已有请求体 | PartialObject（待逐字段展开） | [server/internal/app/resources.go:129](../server/internal/app/resources.go#L129) |
| GET | `/tasks` | 本人确认待办 | 用户Cookie | 无 | JSON对象/分支（见OpenAPI） | [server/internal/app/tasks.go:13](../server/internal/app/tasks.go#L13) |
| POST | `/tasks` | 创建确认待办 | 用户Cookie | TaskInput | AppTask | [server/internal/app/tasks.go:23](../server/internal/app/tasks.go#L23) |
| DELETE | `/tasks/{id}` | 删除本人待办 | 用户Cookie | 无 | OK | [server/internal/app/tasks.go:71](../server/internal/app/tasks.go#L71) |
| POST | `/tasks/{id}` | 更新待办 | 用户Cookie | TaskUpdate | AppTask | [server/internal/app/tasks.go:40](../server/internal/app/tasks.go#L40) |

## BFF与内部边界

- Fastify的`ALL /api/v1/*`是Go代理兜底，保留上游状态、内容类型和Set-Cookie；它不是另一个可跳过Go权限的业务接口。BFF不会替浏览器补内部服务token，任意转发`/internal`仍受Go服务身份与会话检查。
- BFF独立`GET /health`是运行进程/模型环境配置检查；Go的`GET /api/v1/health`另外报告MySQL/Redis等，不把configured等同实际Judge安全可用。
- 模型接口包括Resume、JD提取、Plan、动态问题、训练/澄清和Report。未配真实模型明确报错；已保存原文/回答不因模型失败删除。`review`保存评估记录，随后`report`按固定证据形成报告，二者不可合并推断。
- SSE当前产生meta/stage/question/done/error与注释心跳；done仅在Go结果提交成功后persisted=true。当前不产生逐token delta/citation，也没有跨连接token重放；断线先读取面试正式记录。
- `POST /interviews/{id}/runs/{runId}/result`和`failure`路径虽然不含/internal，仍是服务token+用户Cookie的内部提交边界。
- 后台capabilities只要求登录；其他管理路由按表中显式能力。普通注册不获得后台权限；首次管理员必须由本地BOOTSTRAP_ADMIN_EMAIL指定已有账号。审核动作的publish与review能力分别校验。
- 公共检索默认DISPLAY，MODEL用途额外服务token。管理员检索调试是knowledge.read能力；检索始终查当前APPROVED+READY、来源有效期/用途和当前版，无私简历/向量/RRF。

## 独立Judge gateway服务

以下不是浏览器API，不挂在BFF `/api/v1` 下，默认仅回环独立端口。凭据为`Authorization: Bearer <server-token>`；不复用用户Cookie或X-Service-Token。请求可含隐藏测试/驱动/资源上限，因此绝不能转发给浏览器或Agent。

| 方法 | 路径 | 请求/响应 | 边界与错误 |
|---|---|---|---|
| POST | `/v1/executions` | Judge ExecutionSpec；成功返回持久token，首次/精确重放均为HTTP202 | Authorization: Bearer <server-token>；固定协议/哈希/语言/禁网资源校验，400不支持或无效协议/Idempotency-Key不匹配，503存储/执行依赖。提交歧义不会盲重外部代码。 |
| GET | `/v1/executions/{token}` | 受限Judge Result：attempt/版本/哈希/状态/测试统计/资源统计 | Authorization: Bearer <server-token>；404未知token。正式原始stdin/expected/stdout/stderr不返回；无网络/资源隔离仍须真实部署验收。 |

入口见`server/internal/judgegateway/gateway.go`，协议DTO见`server/internal/platform/judge/port.go`。gateway通过HTTP fixture+真实Redis持久token恢复验证；没有真实Judge0容器执行/隔离验收。

## 校准与未完成范围

- 当前清单共125个Go/BFF具体method+path，另外2个独立Judge gateway路由；动态注册的共练/Memory动作已展开，代理兜底不重复计数。
- 结构检查仅证明YAML可解析、路径参数和本地schema引用完整、路由表覆盖当前扫描结果；不替代语义OpenAPI lint、生成客户端、运行时请求校验或每接口HTTP测试。
- 部分复杂响应仍明确PartialObject；DTO字段schema未穷尽必填/枚举/状态/权重/引用归属等业务规则。生成共享类型仍是后续工作，不宣称完成契约codegen。
- 本地原始文件仅提取为内存文本，无对象上传/断点接口。无邮件验证/恢复接口，无任意算法/隐藏测试编辑器，无向量/embedding/RRF接口，无供应商Key管理页面接口，无Electron/RN/语音接口；代码中未发现这些已实现路由。
