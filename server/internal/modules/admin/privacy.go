package admin

import (
	"context"
	"database/sql"
)

// DeleteAccountTx participates in the account tombstone transaction. created_by
// means operator, not rights holder: deleting a moderator account must not revoke
// somebody else's licensed public material or mutate already frozen catalogs.
// The retained credential row is an opaque tombstone required by existing FKs.
func DeleteAccountTx(ctx context.Context, tx *sql.Tx, owner string) error {
	queries := []string{
		`DELETE FROM admin_grants WHERE user_id=?`,
		`UPDATE knowledge_import_rows r JOIN knowledge_imports i ON i.id=r.import_id SET r.input_data=NULL,r.error_message='' WHERE i.created_by=?`,
		`UPDATE knowledge_imports SET state='FAILED' WHERE created_by=? AND state IN ('PREFLIGHT','PROCESSING')`,
		// Only never-approved operator drafts are personal pending work. The
		// immutable public version/history and source's independent license stay.
		`DELETE c FROM knowledge_chunks c JOIN knowledge_versions v ON v.id=c.version_id WHERE v.created_by=? AND v.review_status IN ('DRAFT','IN_REVIEW','REJECTED')`,
		`UPDATE knowledge_index_jobs j JOIN knowledge_versions v ON v.id=j.version_id SET j.state='FAILED',j.lease_until=NULL,j.last_error='ACCOUNT_DELETED' WHERE v.created_by=? AND v.review_status IN ('DRAFT','IN_REVIEW','REJECTED')`,
		`UPDATE knowledge_versions SET title='已删除账号的未发布草稿',body='[账号已删除]',original_url='',rights_statement='',job_direction='',reported_round='',reported_at='',applicable_version='',discussion='',tags=JSON_ARRAY(),review_note='',review_status='WITHDRAWN',index_status='NOT_BUILT',allow_model=FALSE,allow_display=FALSE,revision=revision+1 WHERE created_by=? AND review_status IN ('DRAFT','IN_REVIEW','REJECTED')`,
		`UPDATE catalog_versions SET name='已删除账号的未发布配置',payload=JSON_OBJECT(),validation=JSON_ARRAY(),state='DELETED' WHERE created_by=? AND state IN ('DRAFT','VALIDATED')`,
		`DELETE FROM model_runs WHERE owner_id=?`,
	}
	for _, query := range queries {
		if _, err := tx.ExecContext(ctx, query, owner); err != nil {
			return err
		}
	}
	return Audit(ctx, tx, owner, "account.content_erased", owner, map[string]any{"state": "DELETED", "publicLicensePreserved": true})
}
