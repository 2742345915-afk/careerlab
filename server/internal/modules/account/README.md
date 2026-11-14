# Account module

This module owns credential validation, salted password derivation, short account/session transactions, expiring identity resolution and session revocation. Its `API` is a process-local service boundary. `Repository` exposes only account-owned records; HTTP DTOs never expose credential or session digest records.

The application currently adapts its shared transaction unit of work to this repository. MySQL persists separate account tables through that transitional adapter; this is not yet a dedicated account SQL repository or complete removal of the shared application state. Other business modules authenticate through `Server.Authenticate` or resolve the same account session inside their current transaction. There is no secondary identity database in BFF.

Registration, login and logout return success only after persistence succeeds. Password derivation runs outside the write transaction. Login checks that the same credential is still current before creating a session. Raw tokens appear only in the one-time service result, then the HTTP cookie; storage receives SHA-256 token digests. Existing PBKDF2-HMAC-SHA256 credentials remain compatible.

Account deletion requires the current password and explicit `DELETE` confirmation. Password derivation happens before the deletion transaction; the transaction rechecks the session and credential, replaces the credential with an anonymous tombstone, revokes every session, and calls the owning modules' cleanup hooks on the same SQL transaction. `RequireActiveTx` takes the shared core lock before module receipts/rows, then performs a current read of the account tombstone so late commands cannot restore private data. See `docs/privacy-deletion.md` for the cascade and limits.

Email verification, invitation management and password recovery are not implemented. This module does not claim public account-service readiness.
