package cases

import (
	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/pkg/errors"
)

//go:generate mockgen -source=command_factory.go -destination=./testdata/command_factory.go -package=testdata
type CommandFactory interface {
	NewIntrospectCommand(cjwt string) entities.Command
	NewSignInCommand(userName string, password string) entities.Command
	NewAddUserCommand(user *entities.User) entities.Command
	NewDeleteUserCommand(userID string) entities.Command
	NewUpdateUserCommand(user *entities.UserUpdate) entities.Command
	NewGetLinkedUsersCommand(userID string) entities.Command
	NewAddGroupCommand(title string, linkedID string) entities.Command
	NewGetMentorGroupsCommand(mentorID string) entities.Command
	NewGetUserByIDCommand(userID string) entities.Command
	NewGetGroupTitleByIDCommand(groupID string) entities.Command
	NewDynamicRegisterCommand(userID, provider string) entities.Command
	NewGetAllUsersCommand() entities.Command
	NewGetAllGroupsCommand() entities.Command
}

type commandFactory struct {
	storage       common.Storage
	jwtProvider   common.JWTProvider
	hasher        common.Hasher
	idGenerator   common.IDGenerator
	messageBroker common.MessageBroker
}

type CommandFactoryOption func(*commandFactory)

func WithStorage(storage common.Storage) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.storage = storage
	}
}

func WithJWTProvider(jwtProvider common.JWTProvider) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.jwtProvider = jwtProvider
	}
}

func WithHasher(hasher common.Hasher) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.hasher = hasher
	}
}

func WithIDGenerator(generator common.IDGenerator) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.idGenerator = generator
	}
}

func WithMessageBroker(broker common.MessageBroker) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.messageBroker = broker
	}
}

func (cf *commandFactory) setOptions(opts ...CommandFactoryOption) {
	for _, opt := range opts {
		opt(cf)
	}
}

func NewCommandFactory(opts ...CommandFactoryOption) (CommandFactory, error) {
	factory := &commandFactory{}

	factory.setOptions(opts...)

	if factory.storage == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "storage not set")
	}

	if factory.jwtProvider == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "jwt provider not set")
	}

	if factory.hasher == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "hasher not set")
	}

	if factory.idGenerator == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "id generator not set")
	}

	if factory.messageBroker == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "message broker not set")
	}

	return factory, nil
}

func (cf *commandFactory) NewIntrospectCommand(jwt string) entities.Command {
	return command.NewIntrospectCommand(jwt, cf.storage, cf.jwtProvider)
}

func (cf *commandFactory) NewSignInCommand(userName string, password string) entities.Command {
	return command.NewSignInCommand(cf.storage, cf.jwtProvider, cf.hasher, userName, password)
}

func (cf *commandFactory) NewAddUserCommand(user *entities.User) entities.Command {
	return command.NewAddUserCommand(cf.storage, cf.hasher, cf.idGenerator, user)
}

func (cf *commandFactory) NewDeleteUserCommand(userID string) entities.Command {
	return command.NewDeleteUserCommand(cf.storage, userID)
}

func (cf *commandFactory) NewUpdateUserCommand(userUpdate *entities.UserUpdate) entities.Command {
	return command.NewUpdateUserCommand(cf.storage, cf.hasher, userUpdate)
}

func (cf *commandFactory) NewGetLinkedUsersCommand(userID string) entities.Command {
	return command.NewGetLinkedUsersCommand(cf.storage, userID)
}

func (cf *commandFactory) NewAddGroupCommand(title string, linkedID string) entities.Command {
	return command.NewAddGroupCommand(cf.storage, cf.idGenerator, title, linkedID)
}

func (cf *commandFactory) NewGetMentorGroupsCommand(mentorID string) entities.Command {
	return command.NewGetMentorGroupsCommand(cf.storage, mentorID)
}

func (cf *commandFactory) NewGetUserByIDCommand(userID string) entities.Command {
	return command.NewGetUserByIDCommand(cf.storage, userID)
}

func (cf *commandFactory) NewGetGroupTitleByIDCommand(groupID string) entities.Command {
	return command.NewGetGroupTitleByIDCommand(cf.storage, groupID)
}

func (cf *commandFactory) NewDynamicRegisterCommand(userID, provider string) entities.Command {
	return command.NewDynamicRegisterCommand(cf.storage, cf.idGenerator, cf.messageBroker,
		userID, provider)
}

func (cf *commandFactory) NewGetAllUsersCommand() entities.Command {
	return command.NewGetAllUsersCommand(cf.storage)
}

func (cf *commandFactory) NewGetAllGroupsCommand() entities.Command {
	return command.NewGetAllGroupsCommand(cf.storage)
}
