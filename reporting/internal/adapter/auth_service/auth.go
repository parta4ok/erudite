package authservice

import (
	"context"
	"log/slog"

	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/entities"

	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/auth/client"
	"github.com/parta4ok/kvs/toolkit/pkg/middleware"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	_ cases.AuthClient        = (*AuthService)(nil)
	_ middleware.Introspector = (*AuthService)(nil)
)

type AuthService struct {
	client      *client.AuthClient
	dialOptions []grpc.DialOption
}

type Option func(*AuthService)

func WithDialOptions(opts ...grpc.DialOption) Option {
	return func(srv *AuthService) {
		srv.dialOptions = append(srv.dialOptions, opts...)
	}
}

func NewAuthService(port string, opts ...Option) (*AuthService, error) {
	if port == "" {
		err := errors.Wrap(entities.ErrInvalidParam, "port not set")
		return nil, err
	}

	srv := &AuthService{}

	for _, opt := range opts {
		opt(srv)
	}

	c, err := client.New(port, srv.dialOptions...)
	if err != nil {
		err = errors.Wrap(entities.ErrInternal, "creating auth grpc client failure")
		return nil, err
	}
	srv.client = c

	return srv, nil
}

func (srv *AuthService) GetMentorGroups(ctx context.Context, mentorID string) (
	[]entities.Student, error) {
	slog.Info("GetMentorGroups started", slog.String("mentor_id", mentorID))

	ctx, span, cancel := tracer.Start(ctx, "GetMentorGroups")
	defer cancel()

	req := &authv1.MentorID{
		MentorID: mentorID,
	}

	groups, err := srv.client.GetMentorGroups(ctx, req)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "GetMentorGroups failure: %v", err)
		span.SetError(err)
		slog.Error("GetMentorGroups failure", "error", err.Error())
		return nil, err
	}

	if groups.GetError().GetMessage() != "" {
		err := errors.Wrapf(entities.ErrInternal, "error message: %s", groups.Error.Message)
		span.SetError(err)
		slog.Error("error message", "error", err.Error())
		return nil, err
	}

	slog.Info("GetMentorGroups completed")

	var result = make([]entities.Student, 0, len(groups.GetGroups()))

	for _, group := range groups.GetGroups() {
		for _, student := range group.GetStudents() {
			result = append(result, entities.Student{
				ID:       student.GetId(),
				Name:     student.GetName(),
				FullName: student.GetFullname(),
				Group: entities.Group{
					ID:    group.GetId(),
					Title: group.GetName(),
				},
			})
		}
	}

	return result, nil
}

func (srv *AuthService) GetLinkedUsers(ctx context.Context, id string,
) (*entities.LinkedMentorAndStudent, error) {
	slog.Info("GetLinkedUsers started", slog.String("id", id))

	ctx, span, cancel := tracer.Start(ctx, "GetMentorGroups")
	defer cancel()

	req := &authv1.LinkedID{
		LinkedID: id,
	}

	linkedUsers, err := srv.client.GetLinkedUsers(ctx, req)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "GetLinkedUsers failure: %v", err)
		span.SetError(err)
		slog.Error("GetLinkedUsers failure", "error", err.Error())
		return nil, err
	}

	if linkedUsers.GetError().GetMessage() != "" {
		err := errors.Wrapf(entities.ErrInternal, "error message: %s",
			linkedUsers.GetError().GetMessage())
		span.SetError(err)
		slog.Error("error message", "error", err.Error())
		return nil, err
	}

	// Отсутствие получателя — штатный исход D1: предупреждение пишет только cases (D5).
	if linkedUsers.GetRecipient() == nil || linkedUsers.GetStudent() == nil {
		return nil, errors.Wrap(entities.ErrNotFound, "linked users not found")
	}

	student := &entities.User{
		ID:       linkedUsers.GetStudent().GetId(),
		Name:     linkedUsers.GetStudent().GetUsername(),
		Fullname: linkedUsers.GetStudent().GetFullname(),
		Contacts: linkedUsers.GetStudent().GetContacts(),
		GroupID:  linkedUsers.GetStudent().GetGroupId(),
	}

	mentor := &entities.User{
		ID:       linkedUsers.GetRecipient().GetId(),
		Name:     linkedUsers.GetRecipient().GetUsername(),
		Fullname: linkedUsers.GetRecipient().GetFullname(),
		Contacts: linkedUsers.GetRecipient().GetContacts(),
		GroupID:  linkedUsers.GetRecipient().GetGroupId(),
	}

	slog.Info("GetLinkedUsers completed")
	return &entities.LinkedMentorAndStudent{
		Mentor:  mentor,
		Student: student,
	}, nil
}

func (srv *AuthService) GetUserByID(ctx context.Context, userID string) (*entities.User, error) {
	slog.Info("GetGetUserByID started", slog.String("id", userID))

	ctx, span, cancel := tracer.Start(ctx, "GetUserByID")
	defer cancel()

	req := &authv1.UserID{
		UserID: userID,
	}

	user, err := srv.client.GetUserByID(ctx, req)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "GetUserByID failure: %v", err)
		span.SetError(err)
		slog.Error("GetUserByID failure", "error", err.Error())
		return nil, err
	}

	if user.GetError().GetMessage() != "" {
		err := errors.Wrapf(entities.ErrInternal, "error message: %s",
			user.GetError().GetMessage())
		span.SetError(err)
		slog.Error("error message", "error", err.Error())
		return nil, err
	}

	if user.GetUser() == nil {
		return nil, errors.Wrap(entities.ErrNotFound, "user not found")
	}

	return &entities.User{
		ID:       user.GetUser().GetId(),
		Name:     user.GetUser().GetUsername(),
		Fullname: user.GetUser().GetFullname(),
		Contacts: user.GetUser().GetContacts(),
		GroupID:  user.GetUser().GetGroupId(),
	}, nil
}

func (srv *AuthService) GetGroupTitleByID(ctx context.Context, groupID string) (string, error) {
	slog.Info("GetGroupTitleByID started", slog.String("id", groupID))
	ctx, span, cancel := tracer.Start(ctx, "GetGroupTitleByID")
	defer cancel()

	req := &authv1.GroupID{
		GroupID: groupID,
	}

	group, err := srv.client.GetGroupTitleByID(ctx, req)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "GetGroupTitleByID failure: %v", err)
		span.SetError(err)
		slog.Error("GetGroupTitleByID failure", "error", err.Error())
		return "", err
	}

	if group.GetError().GetMessage() != "" {
		err := errors.Wrapf(entities.ErrInternal, "error message: %s",
			group.GetError().GetMessage())
		span.SetError(err)
		slog.Error("error message", "error", err.Error())
		return "", err
	}

	if group.GetGroup() == nil {
		return "", errors.Wrap(entities.ErrNotFound, "group not found")
	}

	return group.GetGroup().GetName(), nil
}

func (srv *AuthService) Introspect(ctx context.Context, jwt string) (*accessor.Claims, error) {
	slog.Info("Introspect started")

	ctx, span, cancel := tracer.Start(ctx, "Introspect")
	defer cancel()

	req := &authv1.IntrospectRequest{
		Token: jwt,
	}

	resp, err := srv.client.Introspect(ctx, req)
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			err = errors.Wrap(middleware.ErrUnauthorized, "introspect failure")
			span.SetError(err)
			slog.Error("introspect failure", "error", err.Error())
			return nil, err
		}
		err = errors.Wrapf(entities.ErrInternal, "introspect failure: %v", err)
		span.SetError(err)
		slog.Error("introspection failure", "error", err.Error())
		return nil, err
	}

	slog.Info("Introspect completed")

	return &accessor.Claims{
		Username: resp.Claims.Username,
		Subject:  resp.Claims.Subject,
		Rights:   resp.Claims.Rights,
		Audience: resp.Claims.Audience,
		Issuer:   resp.Claims.Issuer,
		GroupID:  resp.Claims.GroupId,
	}, nil
}
