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
	_ entities.Command[string] = (*SignInCommand)(nil)
)

// dummyHash — валидный bcrypt-хэш фиксированной строки: холостое сравнение в
// ветке неизвестного пользователя выравнивает время ответа с веткой неверного
// пароля.
const dummyHash = "$2a$10$Ej7vaCBGKRKWM4/sFVuDAuat8i3hH3lezSktY2DZjT78mSG3wkc12"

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

func (command *SignInCommand) Exec(ctx context.Context) (string, error) {
	slog.Info("SignIn command started")
	ctx, span, cancel := tracer.Start(ctx, "SignInCommandExecSpan")
	defer cancel()

	if command.userName == "" {
		return "", errors.Wrap(entities.ErrInvalidParam, "username is required")
	}

	if command.password == "" {
		return "", errors.Wrap(entities.ErrInvalidParam, "password is required")
	}

	user, err := command.storage.GetUserByUsername(ctx, command.userName)
	if err != nil {
		// Неизвестный пользователь неотличим от неверного пароля: ответ не раскрывает
		// существование имени (design D1, пункт 7).
		if errors.Is(err, entities.ErrNotFound) {
			_, _ = command.hasher.IsHash(ctx, command.password, dummyHash)
			err = errors.Wrap(entities.ErrInvalidPassword, "GetUserByUsername: unknown user")
		} else {
			err = errors.Wrap(err, "GetUserByUsername")
		}
		slog.Error("GetUserByUsername", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	isHash, err := command.hasher.IsHash(ctx, command.password, user.PasswordHash)
	if err != nil {
		err = errors.Wrap(err, "IsHash failure")
		slog.Error("IsHash failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	if !isHash {
		err = errors.Wrap(entities.ErrInvalidPassword, "approvePassword failure")
		slog.Error("approvePassword failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	jwt, err := command.jwtProvider.Generate(user)
	if err != nil {
		err = errors.Wrap(err, "Generate JWT failure")
		slog.Error("Generate JWT failure", "error", err.Error())
		span.SetError(err)
		return "", err
	}

	return jwt, nil
}
