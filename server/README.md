# CareerLab Go 业务服务

唯一业务入口是 `cmd/api`，由 Gin bootstrap 组装进程内模块及有界任务循环。必须配置 `MYSQL_DSN`、`REDIS_URL`、至少24字符 `SERVICE_TOKEN`；没有运行时文件数据库回退。版本化迁移在 `migrations`，sqlc 查询及生成代码在 `internal/platform/mysql`。`MYSQL_MIGRATION_DSN` 用于 DDL，应用身份只需业务 DML。MySQL 是业务事实源，Redis 只存额度、lease 等可重建状态，RabbitMQ 只承载已提交 Outbox 事件。

根目录 `npm run dev` 会读取 `.env`。单独运行 Go 不自动读取 `.env`，须由进程环境传入。默认回环 8080；内网/公网部署、HTTPS、备份和安全 Judge 需单独验收。

核心账号/简历/面试/代码/报告等旧实体保留 Data callback 兼容层：MySQL 事务内整表 hydrate 和 `platform_core_lock` 串行写，具有真实事务与跨实例幂等约束，但仍需逐模块迁移为窄仓库。新增 practice/memory/knowledge/admin/catalog 等使用窄 SQL 边界。显式 DataPath 仅供单元测试 JSON 适配器，不是启动配置。

内部模型上下文/结果写入需要真实用户 session 加 `X-Service-Token`，只凭浏览器传 token 不能换用户身份。用户密码 PBKDF2-HMAC-SHA256，session 存哈希，Cookie HttpOnly/SameSite，修改请求校验 Origin。缺模型或判题服务返回明确失败，不生成固定成功数据。

执行：`go test ./...`、`go vet ./...`、`go build ./cmd/api`。真实集成须显式设置 `MYSQL_TEST_DSN`、`REDIS_TEST_URL`、`RABBITMQ_TEST_URL`，缺环境的 skip 不代表已运行。HTTP 进程验收见根目录 `scripts/accept-api.mjs`、`accept-bff.mjs`；只允许测试 schema 和独立 Redis/MQ 范围。

编程业务只通过 JudgePort 提交固定协议，持久 token、attempt、租约和报告选择互不替代。`cmd/judge-gateway` 是可独立部署的 Judge0 适配器；尚未进行真实隔离执行验收，业务 JUDGE_URL 应保持未配。详细能力和限制以根目录 docs 为准。
