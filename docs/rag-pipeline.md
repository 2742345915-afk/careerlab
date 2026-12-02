# RAG 链路说明

当前链路是“授权知识源/版本 -> 自动解析与复核 -> 清洗 -> 结构化或滑动分块 -> MySQL 稀疏/BM25 与 Qdrant 向量索引 -> 查询改写 -> 双路召回 -> 加权 RRF -> Ollama 重排 -> 最终权限复核 -> 有界上下文”。解析器、Embedding 模型、向量库、改写、权重和重排都由应用默认策略确定，终端用户不选择链路参数。部署环境可覆盖 endpoint/model；服务不可用时自动降级，不让设置界面暴露模式选择。知识源、版本、用途、当前版本、审核状态和有效期在 SQL 中约束；Qdrant 只保存确定性的 chunk ID 和来源元数据，返回结果必须再次从 MySQL hydrate，不能信任向量库返回的正文。

解析支持 TXT、MD、JSON、DOCX、文本 PDF、扫描/图片 PDF 和 PNG/JPEG。知识库导入自动按来源许可调用配置的 MinerU，表格优先使用源数据，图表和图片由 VLM 描述，精确图表测量不会由模型猜值。页眉、页脚和页码会过滤。解析失败、低置信度、可疑替换字符和 DOCX 警告会出现在本次导入返回的 `reviewQueue` 中；目前该队列保存在浏览器导入会话，尚未成为持久化运营队列表。个人简历仍走既有本地解析，不会因为公共知识导入策略而自动发送到知识服务。

结构明显的内容按 Markdown 标题和题目区域切分，结构不明显或超长区域使用 1200 rune、160 rune overlap 的滑动窗口。当前没有真正的模型 tokenizer，因此 chunk 长度是 rune 近似；代码块和复杂版面仍应人工抽查。

向量服务采用 OpenAI-compatible `/embeddings`，默认本地 Qwen embedding + Qdrant；部署可以覆盖服务地址、模型和维度。维度、模型、embedding endpoint、Qdrant endpoint 组成 profile；改动其中任意项会产生新的 vector space。DenseWorker 通过租约、最多三次尝试、平方退避和 tombstone 删除保证可恢复；稠密向量失败时自动只用 BM25/FULLTEXT/LIKE，关键词失败时自动只用稠密向量，双路都失败才返回错误。改写或精排失败时保留原始查询或 RRF 次序。外部模型只接收允许 `allow_model` 的公共知识文本，个人简历不会进入该链路。

生产检索默认使用向量 0.7、BM25 0.3 的 weighted RRF，平滑常数 60，先扩大候选池再最多重排 24 个候选。Ollama 当前是结构化相关性判断适配器，并不宣称专用 cross-encoder；超时、无效 JSON 或 provider 错误会保留融合顺序并标记 degraded。`score`、`vectorScore` 和 `fusionScore` 分别代表原始或融合信号，不能互相比较。

## 评测

使用运营者提供的真实标注运行：

```powershell
Set-Location server
go run ./cmd/rag-eval -cases .\path\cases.json -k 5
```

输入必须包含 `query`、`relevantChunkIds` 和 `contentType`。工具会比较 VECTOR、LINEAR 和 RRF 的 recall、precision、MRR、nDCG；没有内置业务金标准，也不会凭空生成“7:3 已证明最优”的结论。当前集成测试验证的是 MySQL 权限过滤、Qdrant ID hydrate、失败降级和删除 tombstone，外部模型的语义质量仍需在部署环境用标注集测量。

## 已知边界

MinerU 的纠偏、去噪和 OCR 由默认本地服务负责，本地没有像素级 OCR 实现；图表精确数值不由 VLM 猜测。文本 PDF 中未被文字层发现的嵌入图片无法保证自动检测，已识别的图片会进入人工复核。DOCX 先使用 MinerU，失败时退回 mammoth 原文提取；复杂表格仍应人工复核。改变 Qdrant endpoint 会创建新 profile，旧 endpoint 的索引需要在旧部署仍可访问时完成清理。
