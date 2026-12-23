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
	_ entities.Command = (*SignInCommand)(nil)
)

type SignInCommand struct {
	storage     common.Storage
	jwtProvider common.JWTProvider
	hasher      common.Hasher

	userName string
	password string
}

func NewSignInCommand(storage common.Storage, provider common.JWTProvider,
	hasher common.Hasher, userName string, password string) *SignInCommand {
	return &SignInCommand{
		storage:     storage,
		jwtProvider: provider,
		hasher:      hasher,

		userName: userName,
		password: password,
	}
}

func (command *SignInCommand) Exec(ctx context.Context) (*entities.CommandResult, error) {
	slog.Info("SignIn command started")
	ctx, span, cancel := tracer.Start(ctx, "SignInCommandExecSpan")
	defer cancel()

	if command.userName == "" {
		return nil, errors.Wrap(entities.ErrInvalidParam, "username is required")
	}

	if command.password == "" {
		return nil, errors.Wrap(entities.ErrInvalidParam, "password is required")
	}

	user, err := command.storage.GetUserByUsername(ctx, command.userName)
	if err != nil {
		// Неизвестный пользователь неотличим от неверного пароля: ответ не раскрывает
		// существование имени (design D1, пункт 7).
		if errors.Is(err, entities.ErrNotFound) {
			err = errors.Wrap(entities.ErrInvalidPassword, "GetUserByUsername: unknown user")
		} else {
			err = errors.Wrap(err, "GetUserByUsername")
		}
		slog.Error("GetUserByUsername", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	isHash, err := command.hasher.IsHash(ctx, command.password, user.PasswordHash)
	if err != nil {
		err = errors.Wrap(err, "IsHash failure")
		slog.Error("IsHash failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	if !isHash {
		err = errors.Wrapf(entities.ErrInvalidPassword, "approvePassword failure: %v", err)
		slog.Error("approvePassword failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	jwt, err := command.jwtProvider.Generate(user)
	if err != nil {
		err = errors.Wrap(err, "Generate JWT failure")
		slog.Error("Generate JWT failure", "error", err.Error())
		span.SetError(err)
		return nil, err
	}

	return &entities.CommandResult{Success: true, Message: jwt}, nil
}
