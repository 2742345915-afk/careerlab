# 删除接口与级联边界

依据产品文档第38–39页，账号及单次面试删除先阻止访问，并清除在线私人正文。当前实现使用MySQL同一事务完成访问失效与在线内容清理；事务失败则整体回滚。以下验证不包括外部模型、他人设备副本或数据库备份恢复。

## 单次面试

`DELETE /api/v1/interviews/{id}`，使用本人会话和允许的Origin：

```json
{"expectedVersion":12,"confirm":true}
```

未明确确认返回400，版本冲突返回409，非本人返回404。成功返回`status: DELETED`、`deletedAt`、`accessRevoked: true`、`onlineTextCleared: true`及级联范围。同一所有者重复删除返回相同删除状态。

- 面试保存删除墓碑，清除题目、原始回答、辅助内容、复杂度说明、个性化计划目标、计划提案和请求回执。
- 本场提交清除代码，执行摘要/消息清空；Judge作业置为失败并清除外部token和lease，所有生成run取消。
- 关联评价正文、报告题答/代码归档、评分及建议清除，关联建议决定正文清空，相关复习待办删除。保留无全文的内部标识、规则/版本指纹及删除原因。
- Memory正文、摘要及包含来源内容的请求回执同事务失效清空。相关分享失效。
- 面试、提交、报告列表与详情及所有模型上下文入口拒绝墓碑。迟到模型提交、Memory写入和Judge回包不能恢复内容。
- 原始简历和独立岗位记录保留，其他面试与独立待办不受影响。History提供明确级联提示与确认按钮，成功后清除当前浏览器的该场代码草稿及相关查询缓存。

## 账号

`DELETE /api/v1/account`，使用本人当前会话和允许的Origin：

```json
{"password":"当前密码","confirmation":"DELETE"}
```

没有明确`DELETE`返回400，密码或会话错误返回401。密码PBKDF2验证在事务外完成，最终写事务重新校验当前会话与凭据，防止使用已经撤销的会话或已变更密码。成功清除会话Cookie；所有旧会话立即失效。

- 凭据保留匿名墓碑，原邮箱、昵称、密码hash与salt清空；撤销全部session。
- 本人所有资料正文/声明/分析、岗位JD/要求/分析/投递阶段内容、面试及报告内容和待办按上述策略清理。
- Memory模块删除本人entries、sources、summaries及请求回执。Practice模块清除本人反馈/分享/报名/回执，并使涉及被删账号的私人反馈和相关Memory派生失效；本人主办活动关闭、私人标题/链接清除，其他参与者收到取消事件；参与他人活动释放的席位依截止规则递补。他人的独立活动、反馈和偏好保留。
- 本人站内通知、inbox与outbox投递副本删除。通知投递也检查账号墓碑，已经进入队列的晚事件不会重新生成本人通知。
- 后台权限撤销；本人未发布知识草稿、未发布目录配置、导入输入副本及模型运行元数据清理。`created_by`代表后台操作人，不能据此冒认资料权利人；已批准的独立授权公共资料与已发布目录版本保留，操作人关联到匿名墓碑，必要审核记录不含私人全文。
- 模块写事务在取得业务回执锁前调用`account.RequireActiveTx`：共享core锁和账号墓碑当前读，与删除事务的独占锁形成屏障，阻止删号后的迟到写入。
- Settings提供当前密码与`DELETE`输入，成功后清除查询缓存和当前浏览器的CareerLab会话草稿并返回登录页。

## 已执行证据

真实MySQL测试已验证同事务清除及回滚恢复、他人访问拒绝、版本/密码/明确确认、另一API连接池立即失权、全部session撤销、保留他人数据、Judge晚token/结果拒绝及无来源Memory晚写拒绝。相关测试：

- `TestMySQLInterviewDeletionIsAtomicAndDeniesLateWrites`
- `TestRemoteMySQLDurableDispatchResumesWithoutResubmit/deletionRejectsLateGatewayResponses`
- `TestAccountDeletionRequiresPasswordAndRevokesEverySession`
- `TestMySQLAccountDeletionClearsModulesInOneTransaction`
- `TestMySQLAccountDeletionCleansPrivateCopiesAndPreservesOtherParticipants`

实际Go HTTP验收中的两组覆盖面试级联删除与密码确认删号、其他参与者保留及进程重启后失权，见`api-acceptance-results.json`。前端已通过类型检查和构建，未执行浏览器交互验收。第三方已取得的副本无法远程追回，备份保留与恢复重放删除记录仍需独立部署验收。
