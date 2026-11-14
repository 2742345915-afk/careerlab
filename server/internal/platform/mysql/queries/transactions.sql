-- name: LockCoreState :exec
SELECT id FROM platform_core_lock WHERE id=1 FOR UPDATE;

