# CareerLab BFF

Node BFF 负责同源代理、LangGraph 编排和 SSE 草稿流。模型凭据采用 BYOK：每次模型调用只从当前登录用户的 MySQL 加密配置读取，服务端不读取或回退到全局 `MODEL_API_KEY`、`MODEL_BASE_URL`、`MODEL_NAME`。

用户在工作台「设置 → 我的 AI 服务与 API Key」选择固定供应商（OpenAI、DeepSeek 或阿里云百炼）并保存自己的模型与 API Key。保存时必须重新输入非空 Key；浏览器只显示脱敏末四位，不写入 localStorage/sessionStorage。未配置或已删除 Key 时，所有需要模型的按钮和 BFF 端点都会返回 `MODEL_KEY_REQUIRED`，手工录入、确认和历史读取仍可用。

BFF 通过带当前用户会话和内部服务令牌的请求从 Go 读取凭据；凭据副本绑定本次请求上下文。每次模型尝试前和调用后复核版本，轮换或删除 Key 会阻止旧结果提交。模型调用元数据不包含明文 Key；日志会脱敏 Authorization、Cookie 和 Key 字段。生产供应商 URL 固定在 Go 配置中，loopback provider URL 仅由显式测试 binary 注入。

本地启动需要真实 MySQL、Redis 和 RabbitMQ；BFF 健康端点会报告 `aiCredentialMode: "USER_API_KEY"` 与 `userKeyRequired: true`。测试替身只用于显式验收脚本，不代表真实供应商兼容性、余额或质量。

## 当前输入意图

`POST /api/v1/interviews/:id/intent` 只返回输入的分类建议，不改变业务状态。Go 的本人权限、当前版本、运行任务和场次状态检查在分类前后执行；辅助与暂停、恢复、跳过、结束仍分别由既有 Go 路由校验并提交。

请求为 `{requestId, expectedVersion, text, explicitIntent?}`，严格拒绝额外字段，当前文字最多 8000 字。明确枚举优先，其次完整匹配规则，其余使用服务端结构化模型分类。送给分类模型的负载只有当前 `{text}`；不附加题目、历史回答、简历、岗位、参考资料、Memory、身份或状态。模型未配置时明确失败，不生成替身结论。

分类支持 ANSWER、REPEAT、CLARIFY、HINT、REFERENCE、FEEDBACK、SKIP、PAUSE、RESUME、FINISH，以及 OFF_TOPIC、AMBIGUOUS。低于 0.85 的模型置信度转为 AMBIGUOUS。除 ANSWER 外都要求显式确认；FINISH 还须经过原有结束确认与代码提交选择，分类协议没有删除动作。

Room 的自由输入走“识别意图并发送”；明确的“直接保存为回答”、跳过、暂停等按钮绕过分类。分类期间锁定输入，错误保留原文；含糊结果可选择作为回答保存或保留修改。

定向检查：`node --experimental-strip-types --test apps/bff/src/intent.test.ts`。测试中的 HTTP provider 是明确的本地确定性替身，只验证协议、输入最小化与失败行为，不代表真实模型分类质量。
