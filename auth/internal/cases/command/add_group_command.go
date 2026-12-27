package command

import (
	"context"
	"log/slog"
	"slices"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

var (
	_ entities.Command[string] = (*AddGroupCommand)(nil)
)

type AddGroupCommand struct {
	storage   common.Storage
	generator common.IDGenerator

	rights RightsVocabulary

	title    string
	linkedID string
}

func NewAddGroupCommand(storage common.Storage, generator common.IDGenerator,
	rights RightsVocabulary, title, linkedID string) *AddGroupCommand {
	return &AddGroupCommand{
		storage:   storage,
		generator: generator,

		rights: rights,

		linkedID: linkedID,
		title:    title,
	}
}

func (command *AddGroupCommand) Exec(ctx context.Context) (string, error) {
	slog.Info("AddGroupCommand exec started")
	ctx, span, cancel := tracer.Start(ctx, "AddGroupCommandExecSpan")
	defer cancel()

	if command.title == "" || command.linkedID == "" {
		return "", errors.Wrap(entities.ErrInvalidParam, "linkedID or group title not set")
	}

	mentor, err := command.storage.GetUserByID(ctx, command.linkedID)
	if err != nil {
		err = errors.Wrap(err, "get mentor failure")
		slog.Error("get mentor failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	if !slices.Contains(mentor.Rights, command.rights.Mentor) {
		err := errors.Wrapf(entities.ErrUnprocessableEntity,
			"mentor has no right %q", command.rights.Mentor)
		slog.Error("mentor has no right", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	gid, err := command.generator.Generate(ctx)
	if err != nil {
		err := errors.Wrap(err, "generate failure")
		slog.Error("generate failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	if err := command.storage.AddGroup(ctx, gid, command.title, command.linkedID); err != nil {
		err := errors.Wrap(err, "add group failure")
		slog.Error("add group failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	return gid, nil
}
