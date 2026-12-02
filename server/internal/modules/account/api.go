package account

import "context"

// API is the process-local boundary used by HTTP adapters and other modules.
// Identity is always derived from a server-issued session, never a userId DTO.
type API interface {
	Register(context.Context, Registration) (Authentication, error)
	Login(context.Context, Login) (Authentication, error)
	Authenticate(context.Context, string) (User, error)
	Logout(context.Context, string) error
	CreateRecoveryCode(context.Context, string, string) (string, error)
	Recover(context.Context, Recovery) error
}
