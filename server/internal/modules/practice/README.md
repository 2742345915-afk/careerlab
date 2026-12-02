# 共练与通知后端

按照用户最新要求，本模块使用 MySQL 8.0.16+ 的 InnoDB 事务，推荐 MySQL 8.4。数据库连接必须由主应用注入；不会启动本地数据库、创建数据库或回退到本地文件。迁移位于 `migrations/000002_practice_outbox.*.sql`。

`practice.New(db, authenticate, sourcePort)` 提供以下真实业务端点。可选来源接口由资料所属模块实现，共练不读取另一模块的私有表：

- `GET/POST /api/v1/practices`：查询可见场次、创建草稿。
- `GET/PUT /api/v1/practices/{id}`：查询及带版本编辑。
- `POST /api/v1/practices/{id}/publish`：组织者发布草稿。
- `POST /api/v1/practices/{id}/register`：报名；满员需明确 `autoPromote: true` 同意候补。
- `POST /api/v1/practices/{id}/cancel-registration`：本人取消；截止前同事务按服务器顺序递补。
- `POST /api/v1/practices/{id}/cancel`：组织者取消，所有有效报名同事务停用。
- `POST /api/v1/practices/{id}/reopen`：组织者明确确认后，在开始前重新开放已截止场次并通知、递补。
- `GET /api/v1/practices/{id}/participants`、`POST .../attendance`：限定可见的参与名单和组织者出席登记。
- `GET/PUT /api/v1/practices/{id}/feedback`、`POST .../{feedbackId}/submit|withdraw`：作者草稿、作者与候选人的私人已提交反馈、撤回并清空正文与回执副本。
- `GET/POST /api/v1/practices/{id}/shares`、`POST .../{shareId}/revoke`、`GET .../{shareId}/content`：明确选择的固定资料版本和接收者；每次读取复核当前场次、双方参与状态、共享状态及来源授权。
- `GET /api/v1/notifications`、`POST /api/v1/notifications/{id}/read`、`POST /api/v1/notifications/read-all`：仅收件人可访问。

身份来自账号模块认证，忽略/拒绝输入中的身份字段。变更使用 `requestId` 固定响应回放；同一 ID 不同载荷返回冲突。创建/编辑包含主题、开始/结束/截止时间、容量、公开/私有范围、参与角色、地点、HTTPS 会议链接。发布/编辑/取消还需 `expectedVersion`。组织者不会自动占席。存在有效报名时编辑需 `confirmAffected: true`，并原子记录变更通知；已有报名后只能扩容，不能缩容；扩容会在同一事务按服务器候补顺序递补，且只在截止前执行。截止后的重新开放仍必须通过独立 `reopen` 操作并明确确认。

报名与取消先锁场次，再操作报名行；MySQL READ COMMITTED 下获取锁后重新统计占位。服务端场次计数器分配候补顺序。一人一场唯一约束与请求回执共同防止重复有效报名。注册成功并不等待 MQ，真实状态可以立即查询。

`outbox.NewWorker(db, rabbitURL).Run(ctx)` 在唯一 `cmd/api` 中运行一个有界发布/消费循环。MySQL 中的 Outbox 与业务同事务写入，使用租约、最多8次发布、退避和 DEAD 记录。RabbitMQ 使用持久化 exchange/queue/message、mandatory 路由检查、发布确认；消费者事务写 Inbox 和通知后才 ACK。临时失败通过 TTL 重试队列，最多5次后进入失败队列。消费时对照数据库中的原始收件人与事件，事件 ID 唯一避免重复有效通知。`RetryDead` 是待后台接入的人工检查重试方法，未公开为用户路由。

场次取消和结束会同事务撤销该场全部共享。资料提供者取消报名、接收者取消报名或来源删除也会在当前授权复核中立即失效。组织者不因管理权限获得私人反馈或资料。反馈只描述该次共练，不产生公开信用排名。

账号注销由 core 事务调用 `DeleteAccountTx(ctx, tx, owner)`：移除本人报名、共享、相关双方私人反馈与本人回执；清除主办活动主题、地点、链接等私有字段，关闭活动并给其他有效参与者原子写取消通知。参加他人活动腾出的确认席位仅在截止前按原候补规则递补，保留其他人的活动与无关反馈。反馈来源的双方 Memory 及回执同步失效。`outbox.DeleteRecipientTx` 同事务删除本人通知、Inbox 与事件副本；消费事务与业务写事务先获取账号删除屏障，墓碑后不接受迟到写入。

Workspace 已提供真实 API 共练页面，含创建/编辑/发布、报名与候补、取消/重开、出席、私人反馈和明确接收者共享；Shell 提供通知读取、单条/全部已读和直达场次。工作区与 Shell 的 typecheck、production build 已通过，没有进行浏览器交互或视觉验收。资料来源接口已由 app 适配；源删除在同一 MySQL 事务撤销共享，单纯撤销模型处理授权不会撤销独立共享。反馈撤回会同事务清理作者与候选人的派生 Memory 与请求回执副本。

尚未实现：私有场次邀请范围。当前 `PRIVATE` 场次仅对组织者及已有报名记录可见，尚未提供受邀账号目录/邀请令牌流程；不能把私有可见性误认为已完成邀请产品。来源撤回清理的失败码、授权重试端点和 Console 重试按钮由 `modules/admin` 提供，不能把该管理入口误认为私有场次邀请能力。旧事件通知保存发生时的版本元数据，不修改场次现状，不授权访问私有材料。

验证：最新 clean 隔离 Go 复跑（`go-test-final-recheck-clean-20261115.jsonl`）包含真实 MySQL 8.4.9 的100请求争抢最后一席、候补递补、请求回放、重复消费与伪造收件人拒绝，均通过；反馈/共享/出席/重新开放、反馈撤回派生清理、已有报名后的显式扩容、截止前 FIFO 递补及 Outbox 通知事务断言也通过。模块共享来源使用明确测试接口替身；app 的真实来源删除/模型授权撤销与共享相互独立的 MySQL 集成也通过。运行时用 `MYSQL_TEST_DSN` 指向已迁移专用测试库；未提供变量则明确跳过。测试仅创建随机前缀记录并清理，不自行启动数据库。

`platform/outbox.TestMySQLRabbitMQPublishConsumeAndDuplicateDelivery` 已用实际 RabbitMQ 4.2.2、实际 MySQL 执行 Enqueue→发布确认→Outbox PUBLISHED→Inbox/通知，以及重复真实 AMQP 投递后的有效消息唯一性，已通过。需同时配置 `MYSQL_TEST_DSN` 和 `RABBITMQ_TEST_URL`，否则明确跳过。尚未完成真实进程强杀/节点宕机恢复与压力验收。

`TestMySQLAccountDeletionCleansPrivateCopiesAndPreservesOtherParticipants` 在实际 MySQL 验证账号清理同事务回滚/提交、双方派生撤权、他人业务保留、主办取消通知、参与者腾席递补、通知/事件移除及锁后迟到 Memory/共练写入拒绝，已通过。该测试使用随机账号与活动，仅清理本次拥有的夹具。
