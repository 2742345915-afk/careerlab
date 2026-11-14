package practice

import "time"

type Session struct {
	ID                   string        `json:"id"`
	OrganizerID          string        `json:"organizerId"`
	Title                string        `json:"title"`
	StartsAt             time.Time     `json:"startsAt"`
	EndsAt               time.Time     `json:"endsAt"`
	RegistrationDeadline time.Time     `json:"registrationDeadline"`
	Capacity             int           `json:"capacity"`
	Visibility           string        `json:"visibility"`
	ParticipantRole      string        `json:"participantRole"`
	Location             string        `json:"location"`
	MeetingURL           string        `json:"meetingUrl"`
	Status               string        `json:"status"`
	Version              int           `json:"version"`
	CreatedAt            time.Time     `json:"createdAt"`
	ConfirmedCount       int           `json:"confirmedCount"`
	Registration         *Registration `json:"registration,omitempty"`
}

type Registration struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"sessionId"`
	UserID      string    `json:"userId"`
	Status      string    `json:"status"`
	QueueOrder  int64     `json:"queueOrder"`
	AutoPromote bool      `json:"autoPromote"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type CreateInput struct {
	RequestID            string    `json:"requestId"`
	Title                string    `json:"title"`
	StartsAt             time.Time `json:"startsAt"`
	EndsAt               time.Time `json:"endsAt"`
	RegistrationDeadline time.Time `json:"registrationDeadline"`
	Capacity             int       `json:"capacity"`
	Visibility           string    `json:"visibility"`
	ParticipantRole      string    `json:"participantRole"`
	Location             string    `json:"location"`
	MeetingURL           string    `json:"meetingUrl"`
}

type Command struct {
	RequestID       string `json:"requestId"`
	ExpectedVersion int    `json:"expectedVersion"`
	AutoPromote     bool   `json:"autoPromote"`
}

type UpdateInput struct {
	CreateInput
	ExpectedVersion int  `json:"expectedVersion"`
	ConfirmAffected bool `json:"confirmAffected"`
}

type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                    { return e.Code + ": " + e.Message }
func fail(status int, code, message string) error { return &Error{status, code, message} }
