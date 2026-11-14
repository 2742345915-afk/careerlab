# 当前输入意图

`POST /api/v1/interviews/:id/intent` 只返回输入的分类建议，不改变业务状态。Go 的本人权限、当前版本、运行任务和场次状态检查在分类前后执行；辅助与暂停、恢复、跳过、结束仍分别由既有 Go 路由校验并提交。

请求为 `{requestId, expectedVersion, text, explicitIntent?}`，严格拒绝额外字段，当前文字最多 8000 字。明确枚举优先，其次完整匹配规则，其余使用服务端结构化模型分类。送给分类模型的负载只有当前 `{text}`；不附加题目、历史回答、简历、岗位、参考资料、Memory、身份或状态。模型未配置时明确失败，不生成替身结论。

分类支持 ANSWER、REPEAT、CLARIFY、HINT、REFERENCE、FEEDBACK、SKIP、PAUSE、RESUME、FINISH，以及 OFF_TOPIC、AMBIGUOUS。低于 0.85 的模型置信度转为 AMBIGUOUS。除 ANSWER 外都要求显式确认；FINISH 还须经过原有结束确认与代码提交选择，分类协议没有删除动作。

Room 的自由输入走“识别意图并发送”；明确的“直接保存为回答”、跳过、暂停等按钮绕过分类。分类期间锁定输入，错误保留原文；含糊结果可选择作为回答保存或保留修改。

定向检查：`node --experimental-strip-types --test apps/bff/src/intent.test.ts`。测试中的 HTTP provider 是明确的本地确定性替身，只验证协议、输入最小化与失败行为，不代表真实模型分类质量。
