package accounts

import (
	"context"
	"log/slog"
	"slices"

	"backend/internal/security"
	"backend/internal/store"
)

// UserPatch lists the account fields an administrator may change. Nil fields stay unchanged.
type UserPatch struct {
	Role     *string
	Disabled *bool
}

// ListUsers returns one page of accounts and the total count.
func (s *Service) ListUsers(ctx context.Context, limit, offset int) ([]store.User, int, error) {
	return s.store.Queries().ListUsers(ctx, limit, offset)
}

// PasskeyCounts returns how many passkeys each of the given accounts has; accounts without one are
// missing from the map.
func (s *Service) PasskeyCounts(ctx context.Context, userIDs []string) (map[string]int, error) {
	return s.store.Queries().CountPasskeysByUser(ctx, userIDs)
}

// ResetPasskeys removes every passkey and recovery code of another account and ends its sessions,
// for a user who lost both their device and their codes. At their next sign-in they enroll a new
// passkey after the password. Administrators cannot reset their own passkeys this way.
func (s *Service) ResetPasskeys(ctx context.Context, actor security.Principal, id string) error {
	if id == actor.UserID {
		return ErrSelfModification
	}
	var removed int64
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		if err := q.LockUser(ctx, id); err != nil {
			return err
		}
		var err error
		if removed, err = q.DeleteUserPasskeys(ctx, id); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
	if err != nil {
		return mapUserError(err)
	}
	s.logger.Warn(ctx, eventUserPasskeysReset, "administrator reset the passkeys of an account",
		slog.String("actor_id", actor.UserID), slog.String("user_id", id), slog.Int64("passkeys", removed))
	return nil
}

// CreateUser adds an account with a start password the user must change at first sign-in.
func (s *Service) CreateUser(ctx context.Context, actor security.Principal, username, password, role string) (store.User, error) {
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return store.User{}, err
	}
	user, err := s.store.Queries().CreateUser(ctx, store.NewUser{
		Username:           username,
		PasswordHash:       hash,
		Role:               role,
		MustChangePassword: true,
	})
	if err != nil {
		return store.User{}, mapUserError(err)
	}
	s.logger.Info(ctx, eventUserCreated, "administrator created an account",
		slog.String("actor_id", actor.UserID), slog.String("user_id", user.ID), slog.String("role", role))
	return user, nil
}

// UpdateUser changes role and/or disabled state of an account.
//
// Administrators cannot demote or disable themselves, and the last active administrator can never
// be demoted or disabled, so the instance always keeps someone who can manage it. The check and
// the change run in one transaction with the administrator rows locked.
func (s *Service) UpdateUser(ctx context.Context, actor security.Principal, id string, patch UserPatch) (store.User, error) {
	if id == actor.UserID && removesOwnRights(patch) {
		return store.User{}, ErrSelfModification
	}
	var updated store.User
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		activeAdmins, err := q.LockActiveAdmins(ctx)
		if err != nil {
			return err
		}
		target, err := q.GetUserByID(ctx, id)
		if err != nil {
			return err
		}
		if removesAdministrator(target, patch) && isLastAdmin(activeAdmins, target.ID) {
			return ErrLastAdministrator
		}
		updated, err = s.applyPatch(ctx, q, target, patch)
		return err
	})
	if err != nil {
		return store.User{}, mapUserError(err)
	}
	s.logger.Info(ctx, eventUserUpdated, "administrator updated an account",
		slog.String("actor_id", actor.UserID), slog.String("user_id", updated.ID),
		slog.String("role", updated.Role), slog.Bool("disabled", updated.DisabledAt != nil))
	return updated, nil
}

// ResetPassword sets a new start password for another account and ends its sessions.
func (s *Service) ResetPassword(ctx context.Context, actor security.Principal, id, password string) error {
	if id == actor.UserID {
		return ErrSelfModification
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	err = s.store.InTx(ctx, func(q *store.Queries) error {
		if _, err := q.SetUserPassword(ctx, id, store.PasswordUpdate{PasswordHash: hash, MustChangePassword: true}); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, id)
	})
	if err != nil {
		return mapUserError(err)
	}
	s.logger.Info(ctx, eventUserPasswordSet, "administrator reset a password",
		slog.String("actor_id", actor.UserID), slog.String("user_id", id))
	return nil
}

// DeleteUser removes another account. The last active administrator cannot be deleted.
func (s *Service) DeleteUser(ctx context.Context, actor security.Principal, id string) error {
	if id == actor.UserID {
		return ErrSelfModification
	}
	err := s.store.InTx(ctx, func(q *store.Queries) error {
		activeAdmins, err := q.LockActiveAdmins(ctx)
		if err != nil {
			return err
		}
		if isLastAdmin(activeAdmins, id) {
			return ErrLastAdministrator
		}
		return q.DeleteUser(ctx, id)
	})
	if err != nil {
		return mapUserError(err)
	}
	s.logger.Info(ctx, eventUserDeleted, "administrator deleted an account",
		slog.String("actor_id", actor.UserID), slog.String("user_id", id))
	return nil
}

func (s *Service) applyPatch(ctx context.Context, q *store.Queries, target store.User, patch UserPatch) (store.User, error) {
	updated := target
	var err error
	if patch.Role != nil && *patch.Role != target.Role {
		if updated, err = q.SetUserRole(ctx, target.ID, *patch.Role); err != nil {
			return store.User{}, err
		}
	}
	if patch.Disabled == nil {
		return updated, nil
	}
	if !*patch.Disabled {
		return q.EnableUser(ctx, target.ID)
	}
	if updated, err = q.DisableUser(ctx, target.ID, s.now()); err != nil {
		return store.User{}, err
	}
	return updated, q.DeleteUserSessions(ctx, target.ID)
}

// removesOwnRights reports whether applying patch to one's own account would lock oneself out.
func removesOwnRights(patch UserPatch) bool {
	demotes := patch.Role != nil && *patch.Role != security.RoleAdmin
	disables := patch.Disabled != nil && *patch.Disabled
	return demotes || disables
}

// removesAdministrator reports whether patch takes an active administrator out of service.
func removesAdministrator(target store.User, patch UserPatch) bool {
	if target.Role != security.RoleAdmin || target.DisabledAt != nil {
		return false
	}
	return removesOwnRights(patch)
}

func isLastAdmin(activeAdmins []string, id string) bool {
	return len(activeAdmins) == 1 && slices.Contains(activeAdmins, id)
}
