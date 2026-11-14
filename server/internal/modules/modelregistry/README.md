# Model run provenance

The BFF reports content-free metadata to `POST /api/v1/internal/model-runs` using both its service token and the authenticated user's session. Strict JSON rejects extra fields. Accepted fields are `requestId`, `role` (`RESUME`, `PLAN`, `QUESTION`, `ASSESSMENT`, `PRACTICE`), `model`, `promptVersion`, `parameterHash`, nullable `inputTokens`/`outputTokens`, `durationMs`, `errorCode`, nullable decimal-string `cost`, and `currency`. Unknown usage and cost stay null; null cost requires an empty currency. Prompts, outputs, private evidence, and API keys have no storage fields.

The unique `(owner_id,request_id,role)` key makes exact metadata replay stable. Changed metadata under the same identity returns 409; it cannot overwrite the first record. `GET /api/v1/admin/model-runs` requires `audit.read` and returns up to 200 recent records with a one-way account reference, never the raw account ID. The console displays real saved values and unknown usage explicitly. Environment configuration still owns model addresses, keys, and shared quotas; this is not a secret-editing API or a billing estimator.

The actual MySQL test checks durable replay, changed-payload conflict, nullable unknown usage, opaque owner output, and rejection of an arbitrary prompt field. It does not call an external model.
