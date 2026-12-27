package command

import (
	"context"
	"log/slog"
	"slices"

	"github.com/pkg/errors"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
)

var (
	_ entities.Command[string] = (*UpdateUserCommand)(nil)
)

type UpdateUserCommand struct {
	storage common.Storage
	hasher  common.Hasher

	rights RightsVocabulary

	userUpdate *entities.UserUpdate
}

func NewUpdateUserCommand(storage common.Storage, hasher common.Hasher,
	rights RightsVocabulary, user *entities.UserUpdate) *UpdateUserCommand {
	return &UpdateUserCommand{
		storage: storage,
		hasher:  hasher,

		rights: rights,

		userUpdate: user,
	}
}

func (command *UpdateUserCommand) Exec(ctx context.Context) (string, error) {
	slog.Info("UpdateUserCommand exec started")
	ctx, span, cancel := tracer.Start(ctx, "UpdateUserCommandExecSpan")
	defer cancel()

	if command.userUpdate == nil {
		return "", errors.Wrap(entities.ErrInvalidParam, "user update data is empty")
	}

	if command.userUpdate.Rights != nil {
		for _, right := range *command.userUpdate.Rights {
			if !slices.Contains(command.rights.Rights, right) {
				err := errors.Wrapf(entities.ErrInvalidParam, "unknown right %q", right)
				slog.Error("unknown right", "error", err.Error())
				span.SetError(err)
				return "", err
			}
		}
	}

	if command.userUpdate.PasswordHash != nil {
		if err := entities.ValidatePassword(*command.userUpdate.PasswordHash); err != nil {
			slog.Error("validate password failure", "error", err.Error())
			span.SetError(err)
			return "", err
		}

		hash, err := command.hasher.Hash(ctx, *command.userUpdate.PasswordHash)
		if err != nil {
			err := errors.Wrap(err, "hash password failure")
			slog.Error("hash password failure", "error", err.Error())
			span.SetError(err)
			return "", err
		}
		*command.userUpdate.PasswordHash = hash
	}

	if err := command.storage.UpdateUser(ctx, command.userUpdate, command.rights.Admin); err != nil {
		err = errors.Wrap(err, "update user failure")
		slog.Error("update user failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	slog.Info("UpdateUserCommand exec completed")
	return command.userUpdate.ID, nil
}
