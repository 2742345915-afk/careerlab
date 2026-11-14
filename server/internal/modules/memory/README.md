# 私人 Memory 后端

MySQL 表归本模块所有：`memory_entries`、`memory_sources`、`memory_requests`、`memory_summaries`，迁移为 `000006_practice_memory`。用户确认长期目标/练习偏好，或明确允许再次使用历史反馈后，记忆才为 ACTIVE；AI 建议先是 PROPOSED，不能直接进入模型上下文。没有跨账号共享，也不根据一次回答自动写入能力、人格标签。

`memory.New(db, authenticate, sourcePort)` 提供 `/api/v1/memory` 的私有查询、显式创建、版本化编辑，`/proposals` 的待确认建议，以及 `/{id}/accept|reject|delete`。历史反馈需要 `allowHistoryReuse: true` 并固定来源/版本。每次模型读取使用 `Service.ActiveForModel(ctx, trustedUserID)`，重新检查当前来源授权；无法验证时排除。

`PUT/GET /api/v1/memory/summaries/{interviewId}` 保存派生会话摘要，关联固定 `turnIds` 与来源版本，不更新原始回答。摘要是派生内容，不冒充原始回答或唯一事实库。来源接口由拥有原文的模块实现，检查对象归属、当前撤权/删除、固定版本与实际回答 ID。

`InvalidateSource(ctx, ownerID, sourceKind, sourceID)` 在撤回/删除流程中清空派生正文及幂等请求回执中的副本。即使清理尚未执行，读取和送模仍基于当前来源授权即时阻断。记忆删除/忽略会清空正文与旧请求副本，不能经重放恢复。

来源拥有者通过 `InvalidateSourceTx(ctx, tx, owner, kind, id)` 清理，保持来源删除/模型授权撤回与派生正文/摘要/幂等回执在同一事务提交。生产 `TransactionalSourceAccess` 在同连接获取来源授权锁后复验，再锁 Memory 请求；防止普通来源预检成功之后并发删除、迟到记忆写入明文。只撤回模型授权时不撤销独立的共练共享；共练反馈撤回会清理双方以该反馈为来源的 Memory。

账号注销在同一 core 事务调用 `DeleteAccountTx(ctx, tx, owner)`，物理移除本人全部 entries、sources、summaries 与 requests，不保留可回放的旧正文。所有 Memory 变更在请求回执锁前调用账号 `RequireActiveTx`，以共享 core 锁和当前账号墓碑与注销互斥；注销先提交时迟到的无来源偏好写入也会被拒绝。真实 MySQL 的共练账号清理集成与 app 账号注销集成分别验证跨模块撤权和完整账号流程。

`GET /api/v1/internal/model-context?interviewId=...` 需要用户会话和可信服务 token，复验本人面试及当前来源授权，最多返回20条当前可用、已确认 Memory。`usage=PREFERENCES_ONLY_NOT_ASSESSMENT_EVIDENCE`，用于偏好上下文，不作能力/评分证据。Workspace 设置页提供明确创建、编辑、建议确认/忽略、删除与来源选择，已通过 typecheck/build，没有浏览器操作验收。

本次已在实际 MySQL 8.4.9 测试确认门槛、历史反馈同意、跨账号禁止、版本冲突、摘要 turn 锚点、来源撤权即时禁用、派生清理和私人回执清理；模块单测来源校验使用明确测试替身。app 另使用真实资料/面试来源完成同事务删除/授权撤回、回滚、无关偏好保留、共享不误撤与并发晚写拒绝的集成测试；bootstrap 另验证内部上下文双重身份、20条上限、提议排除和撤权拒绝。整体模型质量、浏览器流程及生产部署仍需分别验收。
