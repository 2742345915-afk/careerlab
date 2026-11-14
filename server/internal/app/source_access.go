package app

import (
	"context"
	"errors"

	"careerlab/server/internal/modules/memory"
)

// ValidateSource is an in-process module boundary. Sharing consent belongs to
// practice; model-processing consent remains separate and is not inferred here.
func (s *Server) ValidateSource(ctx context.Context, ownerID, kind, sourceID string) error {
	if kind != "RESUME_VERSION" {
		return errors.New("unsupported shared source")
	}
	return s.view(ctx, func(d Data) error { _, err := ownedResume(&d, ownerID, sourceID); return err })
}
func (s *Server) ReadSource(ctx context.Context, ownerID, kind, sourceID string) (any, error) {
	if kind != "RESUME_VERSION" {
		return nil, errors.New("unsupported shared source")
	}
	var value any
	err := s.view(ctx, func(d Data) error {
		v, err := ownedResume(&d, ownerID, sourceID)
		if err != nil {
			return err
		}
		value = map[string]any{"id": v.ID, "name": v.Name, "type": v.Type, "version": v.Version, "text": v.Text, "claims": v.Claims}
		return nil
	})
	return value, err
}
func (s *Server) ValidateMemorySource(ctx context.Context, ownerID string, ref memory.SourceRef) error {
	return s.view(ctx, func(d Data) error {
		switch ref.Kind {
		case "RESUME_VERSION":
			v, err := ownedResume(&d, ownerID, ref.ID)
			if err != nil {
				return err
			}
			if !v.Consent || v.Version != ref.Version {
				return errors.New("source unavailable")
			}
			return nil
		case "INTERVIEW":
			i, err := ownedInterview(&d, ownerID, ref.ID)
			if err != nil {
				return err
			}
			if ref.Version < 1 || ref.Version > i.Version {
				return errors.New("source version unavailable")
			}
			if err = ensureSources(&d, i); err != nil {
				return err
			}
			if ref.TurnID != "" {
				for _, turn := range i.Turns {
					if turn.ID == ref.TurnID {
						return nil
					}
				}
				return errors.New("source turn unavailable")
			}
			return nil
		default:
			return errors.New("unsupported memory source")
		}
	})
}

// ValidateModelInterview is the owning-module boundary for trusted model
// context consumers. An authenticated account cannot query another account's
// interview or reuse a source whose current model consent has been withdrawn.
func (s *Server) ValidateModelInterview(ctx context.Context, ownerID, interviewID string) error {
	return s.view(ctx, func(d Data) error {
		i, err := ownedInterview(&d, ownerID, interviewID)
		if err != nil {
			return err
		}
		return ensureSources(&d, i)
	})
}
