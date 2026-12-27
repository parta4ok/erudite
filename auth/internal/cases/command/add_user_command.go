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
	_ entities.Command[string] = (*AddUserCommand)(nil)
)

type AddUserCommand struct {
	storage   common.Storage
	hasher    common.Hasher
	generator common.IDGenerator

	rights RightsVocabulary

	user *entities.User
}

func NewAddUserCommand(storage common.Storage, hasher common.Hasher,
	generator common.IDGenerator, rights RightsVocabulary, user *entities.User) *AddUserCommand {
	return &AddUserCommand{
		storage:   storage,
		hasher:    hasher,
		generator: generator,

		rights: rights,

		user: user,
	}
}

//nolint:funlen //ok
func (command *AddUserCommand) Exec(ctx context.Context) (string, error) {
	slog.Info("AddUserCommand exec started")
	ctx, span, cancel := tracer.Start(ctx, "AddUserCommandExecSpan")
	defer cancel()

	if command.user == nil {
		return "", errors.Wrap(entities.ErrInvalidParam, "user not set")
	}

	for _, right := range command.user.Rights {
		if !slices.Contains(command.rights.Rights, right) {
			err := errors.Wrapf(entities.ErrInvalidParam, "unknown right %q", right)
			slog.Error("unknown right", "error", err.Error())
			span.SetError(err)
			return "", err
		}
	}

	if err := entities.ValidatePassword(command.user.PasswordHash); err != nil {
		slog.Error("validate password failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	userID, err := command.generator.Generate(ctx)
	if err != nil {
		err := errors.Wrap(err, "generate failure")
		slog.Error("generate failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	hash, err := command.hasher.Hash(ctx, command.user.PasswordHash)
	if err != nil {
		err := errors.Wrap(err, "hash password failure")
		slog.Error("hash password failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	user := &entities.User{
		ID:           userID,
		Username:     command.user.Username,
		PasswordHash: hash,
		FullName:     command.user.FullName,
		Rights:       command.user.Rights,
		Contacts:     command.user.Contacts,
		GroupID:      command.user.GroupID,
	}

	if err := command.storage.StoreUser(ctx, user); err != nil {
		err = errors.Wrap(err, "store user failure")
		slog.Error("store user failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	slog.Info("AddUserCommand exec completed")
	return user.ID, nil
}
