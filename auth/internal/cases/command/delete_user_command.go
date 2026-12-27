package command

import (
	"context"
	"log/slog"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

var (
	_ entities.Command[struct{}] = (*DeleteUserCommand)(nil)
)

type DeleteUserCommand struct {
	storage common.Storage
	rights  RightsVocabulary

	userID string
}

func NewDeleteUserCommand(storage common.Storage, rights RightsVocabulary,
	userID string) *DeleteUserCommand {
	return &DeleteUserCommand{
		storage: storage,
		rights:  rights,

		userID: userID,
	}
}

func (command *DeleteUserCommand) Exec(ctx context.Context) (struct{}, error) {
	slog.Info("DeleteUserCommand started")
	ctx, span, cancel := tracer.Start(ctx, "DeleteUserCommandExecSpan")
	defer cancel()

	if command.userID == "" {
		return struct{}{}, errors.Wrap(entities.ErrInvalidParam, "userID is incorrect")
	}

	if err := command.storage.RemoveUser(ctx, command.userID, command.rights.Admin); err != nil {
		err = errors.Wrap(err, "RemoveUser failure")
		slog.Error("RemoveUser failure", "error", err.Error())
		span.SetError(err)
		return struct{}{}, err
	}

	slog.Info("DeleteUserCommand exec completed")
	return struct{}{}, nil
}
