package cases

import (
	"slices"

	"github.com/parta4ok/kvs/auth/internal/cases/command"
	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/pkg/errors"
)

//go:generate mockgen -source=command_factory.go -destination=./testdata/command_factory.go -package=testdata
type CommandFactory interface {
	NewIntrospectCommand(cjwt string) entities.Command[*entities.UserClaims]
	NewSignInCommand(userName string, password string) entities.Command[string]
	NewAddUserCommand(user *entities.User) entities.Command[string]
	NewDeleteUserCommand(userID string) entities.Command[struct{}]
	NewUpdateUserCommand(user *entities.UserUpdate) entities.Command[string]
	NewGetLinkedUsersCommand(userID string) entities.Command[*entities.LinkedUsers]
	NewAddGroupCommand(title string, linkedID string) entities.Command[string]
	NewGetMentorGroupsCommand(mentorID string) entities.Command[[]*entities.Group]
	NewGetUserByIDCommand(userID string) entities.Command[*entities.User]
	NewGetGroupTitleByIDCommand(groupID string) entities.Command[string]
	NewDynamicRegisterCommand(userID, provider string) entities.Command[struct{}]
	NewGetAllUsersCommand() entities.Command[[]*entities.User]
	NewGetAllGroupsCommand() entities.Command[[]*entities.Group]
}

type commandFactory struct {
	storage       common.Storage
	jwtProvider   common.JWTProvider
	hasher        common.Hasher
	idGenerator   common.IDGenerator
	messageBroker common.MessageBroker
	rights        command.RightsVocabulary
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

func WithRightsVocabulary(rights command.RightsVocabulary) CommandFactoryOption {
	return func(cf *commandFactory) {
		cf.rights = rights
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

	if len(factory.rights.Rights) == 0 {
		return nil, errors.Wrap(entities.ErrInvalidParam, "rights vocabulary not set")
	}

	for _, name := range []string{factory.rights.Admin, factory.rights.Mentor} {
		if !slices.Contains(factory.rights.Rights, name) {
			return nil, errors.Wrapf(entities.ErrInvalidParam, "rights vocabulary lacks %q", name)
		}
	}

	return factory, nil
}

func (cf *commandFactory) NewIntrospectCommand(jwt string) entities.Command[*entities.UserClaims] {
	return command.NewIntrospectCommand(jwt, cf.storage, cf.jwtProvider)
}

func (cf *commandFactory) NewSignInCommand(userName string,
	password string) entities.Command[string] {
	return command.NewSignInCommand(cf.storage, cf.jwtProvider, cf.hasher, userName, password)
}

func (cf *commandFactory) NewAddUserCommand(user *entities.User) entities.Command[string] {
	return command.NewAddUserCommand(cf.storage, cf.hasher, cf.idGenerator, cf.rights, user)
}

func (cf *commandFactory) NewDeleteUserCommand(userID string) entities.Command[struct{}] {
	return command.NewDeleteUserCommand(cf.storage, cf.rights, userID)
}

func (cf *commandFactory) NewUpdateUserCommand(
	userUpdate *entities.UserUpdate) entities.Command[string] {
	return command.NewUpdateUserCommand(cf.storage, cf.hasher, cf.rights, userUpdate)
}

func (cf *commandFactory) NewGetLinkedUsersCommand(
	userID string) entities.Command[*entities.LinkedUsers] {
	return command.NewGetLinkedUsersCommand(cf.storage, userID)
}

func (cf *commandFactory) NewAddGroupCommand(title string,
	linkedID string) entities.Command[string] {
	return command.NewAddGroupCommand(cf.storage, cf.idGenerator, cf.rights, title, linkedID)
}

func (cf *commandFactory) NewGetMentorGroupsCommand(
	mentorID string) entities.Command[[]*entities.Group] {
	return command.NewGetMentorGroupsCommand(cf.storage, mentorID)
}

func (cf *commandFactory) NewGetUserByIDCommand(userID string) entities.Command[*entities.User] {
	return command.NewGetUserByIDCommand(cf.storage, userID)
}

func (cf *commandFactory) NewGetGroupTitleByIDCommand(
	groupID string) entities.Command[string] {
	return command.NewGetGroupTitleByIDCommand(cf.storage, groupID)
}

func (cf *commandFactory) NewDynamicRegisterCommand(userID,
	provider string) entities.Command[struct{}] {
	return command.NewDynamicRegisterCommand(cf.storage, cf.idGenerator, cf.messageBroker,
		userID, provider)
}

func (cf *commandFactory) NewGetAllUsersCommand() entities.Command[[]*entities.User] {
	return command.NewGetAllUsersCommand(cf.storage)
}

func (cf *commandFactory) NewGetAllGroupsCommand() entities.Command[[]*entities.Group] {
	return command.NewGetAllGroupsCommand(cf.storage)
}
