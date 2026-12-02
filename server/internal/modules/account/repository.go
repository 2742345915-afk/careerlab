package account

import "context"

// Reader exposes account-owned records, never another module's data.
type Reader interface {
	FindByEmail(email string) (Credential, bool)
	FindByID(id string) (Credential, bool)
	FindSession(tokenHash string) (Session, bool)
	FindRecoveryCode(email string) (Credential, RecoveryCode, bool)
	FindEmailTokenByDigest(digest, kind string) (Credential, EmailToken, bool)
}

type Writer interface {
	Reader
	SaveCredential(Credential)
	SaveSession(tokenHash string, session Session)
	DeleteSession(tokenHash string)
	SaveRecoveryCode(userID string, code RecoveryCode)
	DeleteRecoveryCode(userID string)
	DeleteSessionsByUser(userID string)
	SaveEmailToken(userID string, token EmailToken)
	DeleteEmailToken(userID, kind string)
}

// Repository executes short read/write transactions. An Update error must roll
// back every mutation, including credential creation and session issuance.
// Password derivation happens before entering Update.
type Repository interface {
	View(context.Context, func(Reader) error) error
	Update(context.Context, func(Writer) error) error
}
