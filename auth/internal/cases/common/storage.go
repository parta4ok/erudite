package common

import (
	"context"

	"github.com/parta4ok/kvs/auth/internal/entities"
)

//go:generate mockgen -source=storage.go -destination=./testdata/storage.go -package=testdata
type Storage interface {
	GetUserByID(ctx context.Context, userID string) (*entities.User, error)
	GetUserByUsername(ctx context.Context, userName string) (*entities.User, error)
	GetLinkedUsers(ctx context.Context, userID string) (*entities.LinkedUsers, error)
	StoreUser(ctx context.Context, user *entities.User) error
	UpdateUser(ctx context.Context, user *entities.UserUpdate, protectedRight string) error
	RemoveUser(ctx context.Context, userID, protectedRight string) error
	AddGroup(ctx context.Context, gid, title, mentorID string) error
	GetMentorGroups(ctx context.Context, mentorID string) ([]*entities.Group, error)
	GetGroupTitleByID(ctx context.Context, groupID string) (string, error)
	GetAllUsers(ctx context.Context) ([]*entities.User, error)
	GetAllGroups(ctx context.Context) ([]*entities.Group, error)
	StoreDynamicRegistrations(ctx context.Context, reg *entities.DynamicRegistrationParameters) error
}
