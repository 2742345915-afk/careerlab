package modelcredential

import (
	"context"
	"database/sql"
	"errors"

	"careerlab/server/internal/modules/account"
)

const rotationBatchSize = 100

var errRotationKeysRequired = errors.New("distinct valid current and previous model credential keys are required")

// RotateAll migrates every configured credential to the current encryption key.
// It is an operational migration method and must never be exposed over HTTP.
// The returned count includes only rows re-encrypted by this call. Re-running
// after interruption is safe because current-key rows are left untouched.
func (s *Service) RotateAll(ctx context.Context) (int64, error) {
	if s.aead == nil || s.previous == nil {
		return 0, errRotationKeysRequired
	}
	if err := s.ready(); err != nil {
		return 0, err
	}

	var cursor string
	var cursorSet bool
	var rotated int64
	for {
		if err := ctx.Err(); err != nil {
			return rotated, err
		}
		query := `SELECT owner_id FROM account_model_credentials WHERE ciphertext IS NOT NULL`
		args := []any{}
		if cursorSet {
			query += ` AND owner_id>?`
			args = append(args, cursor)
		}
		query += ` ORDER BY owner_id LIMIT ?`
		args = append(args, rotationBatchSize)
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return rotated, err
		}
		owners := make([]string, 0, rotationBatchSize)
		for rows.Next() {
			var owner string
			if err = rows.Scan(&owner); err != nil {
				rows.Close()
				return rotated, err
			}
			owners = append(owners, owner)
		}
		err = rows.Err()
		closeErr := rows.Close()
		if err != nil {
			return rotated, err
		}
		if closeErr != nil {
			return rotated, closeErr
		}
		if len(owners) == 0 {
			return rotated, nil
		}
		for _, owner := range owners {
			if err = ctx.Err(); err != nil {
				return rotated, err
			}
			changed, rotateErr := s.rotateOwner(ctx, owner)
			if errors.Is(rotateErr, account.ErrUnauthenticated) {
				// Account deletion won the shared account lock; deletion clears the
				// ciphertext in its transaction, so there is nothing to migrate.
				cursor = owner
				cursorSet = true
				continue
			}
			if rotateErr != nil {
				return rotated, rotateErr
			}
			if changed {
				rotated++
			}
			cursor = owner
			cursorSet = true
		}
	}
}

func (s *Service) rotateOwner(ctx context.Context, owner string) (bool, error) {
	tx, err := s.begin(ctx, owner, false)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var provider string
	var version int64
	var ciphertext, nonce []byte
	err = tx.QueryRowContext(ctx, `SELECT provider,credential_version,ciphertext,nonce FROM account_model_credentials WHERE owner_id=? FOR UPDATE`, owner).Scan(&provider, &version, &ciphertext, &nonce)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && len(ciphertext) == 0) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if _, ok := s.provider(provider); !ok || len(nonce) != s.aead.NonceSize() {
		return false, fail(503, "MODEL_CREDENTIAL_UNAVAILABLE", "模型密钥不可用，请重新配置")
	}
	plain, usedPrevious, err := s.decrypt(owner, provider, version, nonce, ciphertext)
	if err != nil {
		return false, fail(503, "MODEL_CREDENTIAL_UNAVAILABLE", "模型密钥不可用，请重新配置")
	}
	rotatedNonce, rotatedCiphertext, changed, err := s.reencryptPrevious(owner, provider, version, plain, usedPrevious)
	for n := range plain {
		plain[n] = 0
	}
	if err != nil {
		return false, err
	}
	if !changed {
		return false, tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE account_model_credentials SET ciphertext=?,nonce=?,updated_at=UTC_TIMESTAMP(6) WHERE owner_id=? AND credential_version=? AND ciphertext=? AND nonce=?`, rotatedCiphertext, rotatedNonce, owner, version, ciphertext, nonce)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected != 1 {
		return false, errors.New("model credential changed during key rotation")
	}
	return true, tx.Commit()
}
