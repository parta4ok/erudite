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
	_ entities.Command = (*GetMentorGroupsCommand)(nil)
)

type GetMentorGroupsCommand struct {
	storage common.Storage

	mentorID string
}

func NewGetMentorGroupsCommand(storage common.Storage, mentorID string) *GetMentorGroupsCommand {
	return &GetMentorGroupsCommand{
		storage: storage,

		mentorID: mentorID,
	}
}

func (command *GetMentorGroupsCommand) Exec(ctx context.Context) (*entities.CommandResult, error) {
	slog.Info("GetMentorGroupsCommand exec started")
	ctx, span, cancel := tracer.Start(ctx, "GetMentorGroupsCommandExecSpan")
	defer cancel()

	if command.mentorID == "" {
		return nil, errors.Wrap(entities.ErrInvalidParam, "mentorID not set")
	}

	groups, err := command.storage.GetMentorGroups(ctx, command.mentorID)
	if err != nil {
		err = errors.Wrap(err, "get mentor groups")
		slog.Error("get mentor groups", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	result := &entities.CommandResult{
		Success: true,
		Payload: groups,
	}
	slog.Info("GetMentorGroupsCommand exec finished")
	return result, nil
}
