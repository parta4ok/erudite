package command

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"time"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

var (
	_ entities.Command[struct{}] = (*DynamicRegisterCommand)(nil)
)

const (
	DefaultDuration = time.Minute * 2
)

var (
	DefaultProviders = []string{"telegram", "email", "max"}
)

type DynamicRegisterCommand struct {
	storage       common.Storage
	generator     common.IDGenerator
	messageBroker common.MessageBroker

	provider string
	userID   string
}

func NewDynamicRegisterCommand(
	storage common.Storage,
	generator common.IDGenerator,
	messageBroker common.MessageBroker,
	userID string,
	provider string,
) *DynamicRegisterCommand {
	return &DynamicRegisterCommand{
		storage:       storage,
		messageBroker: messageBroker,
		generator:     generator,

		userID:   userID,
		provider: provider,
	}
}

//nolint:funlen //ok
func (cmd *DynamicRegisterCommand) Exec(ctx context.Context) (struct{}, error) {
	slog.Info("DynamicRegisterCommand started")
	ctx, span, cancel := tracer.Start(ctx, "DynamicRegisterCommandExecSpan")
	defer cancel()

	if cmd.userID == "" {
		err := errors.Wrap(entities.ErrInvalidParam, "userID is incorrect")
		span.SetError(err)
		return struct{}{}, err
	}

	existingUser, err := cmd.storage.GetUserByUsername(ctx, cmd.userID)
	if err != nil {
		if !errors.Is(err, entities.ErrNotFound) {
			err := errors.Wrapf(err, "get user by name '%s' failed", cmd.userID)
			span.SetError(err)
			return struct{}{}, err
		}
	}

	if existingUser != nil {
		err := errors.Wrapf(entities.ErrAlreadyExists, "user with name '%s' already exist", cmd.userID)
		span.SetError(err)
		return struct{}{}, err
	}

	if !slices.Contains(DefaultProviders, cmd.provider) {
		err := errors.Wrapf(entities.ErrInvalidParam, "provider %s is not available", cmd.provider)
		span.SetError(err)
		return struct{}{}, err
	}

	combination, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "generated big int failure: %v", err)
		span.SetError(err)
		return struct{}{}, err
	}

	code := fmt.Sprintf("%04d", combination.Int64())
	user, err := entities.NewDynamicUser(cmd.userID, cmd.provider)
	if err != nil {
		err := errors.Wrap(err, "creating dynamic user failure")
		span.SetError(err)
		return struct{}{}, err
	}

	event, err := entities.NewBaseEvent(entities.NotificationAboutShortPassword, []byte(code), user)
	if err != nil {
		err := errors.Wrap(err, "creating base event failure")
		span.SetError(err)
		return struct{}{}, err
	}

	if err := cmd.messageBroker.SendEvent(ctx, event); err != nil {
		err := errors.Wrap(err, "send event failure")
		span.SetError(err)
		return struct{}{}, err
	}

	registrationID, err := cmd.generator.Generate(ctx)
	if err != nil {
		err := errors.Wrap(err, "generated sessionID failure")
		span.SetError(err)
		return struct{}{}, err
	}

	registration, err := entities.NewDynamicRegistrationParameters(registrationID, code,
		cmd.userID, cmd.provider, DefaultDuration)
	if err != nil {
		err := errors.Wrap(err, "new dynamic registration failure")
		span.SetError(err)
		return struct{}{}, err
	}

	if err := cmd.storage.StoreDynamicRegistrations(ctx, registration); err != nil {
		err := errors.Wrap(err, "store dynamic registration failure")
		span.SetError(err)
		return struct{}{}, err
	}

	return struct{}{}, nil
}
