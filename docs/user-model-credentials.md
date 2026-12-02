# 用户模型凭据（BYOK）

CareerLab 初版不提供平台级模型密钥。每位用户必须在工作台「设置 → 我的 AI 服务与 API Key」选择供应商、填写模型和自己的 API Key；未配置时，依赖模型的功能明确不可用并返回 `MODEL_KEY_REQUIRED`。手工录入、逐行 JD 提取、人工确认、保存回答和查看历史不依赖模型。

当前可选供应商由 Go 后端固定提供：OpenAI、DeepSeek、阿里云百炼。生产 URL 不接受用户提交的任意地址；测试 binary 才能显式覆盖为 loopback fixture。保存接口要求每次重新输入非空 Key，GET/DELETE 只返回配置状态、供应商、模型、版本和脱敏末四位提示，不回显明文。前端不会把 Key 写入 localStorage、sessionStorage 或日志。

Go 将 Key 以 AES-256-GCM 密文保存在 MySQL，密文的 AAD 绑定账号、供应商和凭据版本。服务端主密钥为私密 `.env` 的 `MODEL_CREDENTIAL_ENCRYPTION_KEY`，只在本机私密账号文件中备份，不能放进源码压缩包。删除 Key 或删除账号会清除密文和 nonce，并保留递增版本墓碑；主密钥丢失后无法解读旧密文，用户需要重新配置 Key。

主密钥轮换时先生成新的 32 字节 Base64 主密钥，把旧值放入 `MODEL_CREDENTIAL_ENCRYPTION_KEY_PREVIOUS`，再运行 `server/cmd/rotate-model-credentials`。该命令要求当前/旧密钥同时存在且不同，按批次将旧密文重加密为新密文，保留 `credential_version`，跳过已删除墓碑，只输出迁移行数；重复运行是幂等的。完成后删除 `MODEL_CREDENTIAL_ENCRYPTION_KEY_PREVIOUS` 并重启服务。轮换前后必须保留受限配置备份并在独立测试库演练，不能只备份数据库密文。

BFF 每次模型尝试（包含一次结构修正）前及调用后复核当前用户的凭据版本。轮换或删除 Key 后，旧版本结果不会继续提交；已经保存的回答、规则意图和持久化报告仍可读取。内部取用凭据的接口同时要求本人会话 Cookie 和服务令牌，公开配置接口从不返回明文。

本地验收使用确定性的 HTTP provider fixture 验证用户隔离、轮换、删除、并发和无全局环境变量回退；这些结果不代表真实供应商的权限、余额、费用、条款、流兼容性或语义质量。完整证据见 `bff-byok-acceptance-results.json`、`load-byok-acceptance-results.json` 和 `verification.md`。
