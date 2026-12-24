package private

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	"github.com/parta4ok/kvs/auth/internal/cases"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

const PortType = "grpc_private"

type AuthService struct {
	authv1.UnimplementedAuthServiceServer
	factory cases.CommandFactory
}

// commandStatus переводит ошибку команды в статус-код gRPC (docs/adr/grpc-error-statuses.md).
func commandStatus(err error) error {
	switch {
	case errors.Is(err, entities.ErrInvalidParam):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, entities.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

//nolint:funlen,dupl //ok
func (a *AuthService) Introspect(ctx context.Context, req *authv1.IntrospectRequest,
) (*authv1.IntrospectResponse, error) {
	slog.Info("Introspect started")
	ctx, span, cancel := tracer.Start(ctx, "IntrospectGRPCHandlerSpan")
	defer cancel()

	token := req.Token
	if token == "" {
		err := errors.Wrap(entities.ErrInvalidJWT, "jwt token is empty")
		slog.Error("jwt token is empty", "error", err.Error())
		span.SetError(err)
		return nil, status.Error(codes.Unauthenticated, err.Error())
	}

	res, err := a.factory.NewIntrospectCommand(token).Exec(ctx)
	if err != nil {
		slog.Error("introspect command exec failure", "error", err.Error())
		span.SetError(err)

		if errors.Is(err, entities.ErrInvalidJWT) ||
			errors.Is(err, entities.ErrNotFound) {
			return nil, status.Error(codes.Unauthenticated, err.Error())
		}
		return nil, status.Error(codes.Internal, err.Error())
	}

	if res == nil {
		err := errors.Wrap(entities.ErrInternal, "command result is nil")
		slog.Error("command result is nil", "error", err.Error())
		span.SetError(err)
		return nil, status.Error(codes.Internal, err.Error())
	}

	userClaims, ok := res.Payload.(*entities.UserClaims)
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "assert claims failure")
		slog.Error("assert claims failure", "error", err.Error())
		span.SetError(err)
		return nil, status.Error(codes.Internal, err.Error())
	}

	resp := &authv1.IntrospectResponse{
		Claims: &authv1.UserClaims{
			Username: userClaims.Username,
			Issuer:   userClaims.Issuer,
			Audience: userClaims.Audience,
			Subject:  userClaims.Subject,
			Rights:   userClaims.Rights,
			GroupId:  userClaims.GroupID,
		},
	}

	return resp, nil
}

func (a *AuthService) GetLinkedUsers(ctx context.Context, req *authv1.GetLinkedUsersRequest,
) (*authv1.LinkedUsersResponse, error) {
	slog.Info("GetLinkedUsers started")
	ctx, span, cancel := tracer.Start(ctx, "GetLinkedUsersGRPCHandlerSpan")
	defer cancel()

	res, err := a.factory.NewGetLinkedUsersCommand(req.GetStudentId()).Exec(ctx)
	if err != nil {
		err = errors.Wrap(err, "get user command exec failure")
		slog.Error("get user command exec failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	if res == nil {
		err := errors.Wrap(entities.ErrInternal, "command result is nil")
		slog.Error("command result is nil", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	if !res.Success {
		err := errors.Wrap(entities.ErrInternal, "get user command exec failure")
		slog.Error("get user command exec failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	userData, ok := res.Payload.(*entities.LinkedUsers)
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "assert linked users data failure")
		slog.Error("assert linked users data failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	var recipient *authv1.UserInfo
	if userData.Recipient != nil {
		recipient = &authv1.UserInfo{
			Id:       userData.Recipient.ID,
			Username: userData.Recipient.Username,
			Fullname: userData.Recipient.FullName,
			Rights:   userData.Recipient.Rights,
			Contacts: userData.Recipient.Contacts,
			GroupId:  userData.Recipient.GroupID,
		}
	}

	resp := &authv1.LinkedUsersResponse{
		Recipient: recipient,
		Student: &authv1.UserInfo{
			Id:       userData.Student.ID,
			Username: userData.Student.Username,
			Fullname: userData.Student.FullName,
			Rights:   userData.Student.Rights,
			Contacts: userData.Student.Contacts,
			GroupId:  userData.Student.GroupID,
		},
	}

	return resp, nil
}

func (a *AuthService) GetMentorGroups(ctx context.Context, req *authv1.GetMentorGroupsRequest,
) (*authv1.GroupsResponse, error) {
	slog.Info("GetMentorGroups started")
	ctx, span, cancel := tracer.Start(ctx, "GetMentorGroupsGRPCHandlerSpan")
	defer cancel()

	res, err := a.factory.NewGetMentorGroupsCommand(req.GetMentorId()).Exec(ctx)
	if err != nil {
		err = errors.Wrap(err, "GetMentorGroupsCommand execution failed")
		slog.Error("GetMentorGroupsCommand execution failed", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	if res == nil {
		err := errors.Wrap(entities.ErrInternal, "command result is nil")
		slog.Error("command result is nil", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	groups, ok := res.Payload.([]*entities.Group)
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "cast command result failure")
		slog.Error("cast command result failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	groupsResp := &authv1.GroupsResponse{}
	for _, group := range groups {
		var (
			groupResp = &authv1.Group{}
		)
		groupResp.Id = group.GetID()
		groupResp.Name = group.GetName()
		groupResp.Students = make([]*authv1.Student, 0, len(group.GetStudents()))
		for _, student := range group.GetStudents() {
			var (
				studentResp = &authv1.Student{}
			)
			studentResp.Id = student.GetID()
			studentResp.Username = student.GetName()
			studentResp.Fullname = student.GetFullname()

			groupResp.Students = append(groupResp.Students, studentResp)
		}
		groupsResp.Groups = append(groupsResp.Groups, groupResp)
	}

	return groupsResp, nil
}

func (a *AuthService) GetUserByID(ctx context.Context, req *authv1.GetUserByIDRequest,
) (*authv1.UserInfoResponse, error) {
	slog.Info("GetUserByID started")
	ctx, span, cancel := tracer.Start(ctx, "GetUserByIDGRPCHandlerSpan")
	defer cancel()

	res, err := a.factory.NewGetUserByIDCommand(req.GetUserId()).Exec(ctx)
	if err != nil {
		err = errors.Wrap(err, "GetUserByIDCommand execution failed")
		slog.Error("GetUserByIDCommand execution failed", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	if res == nil {
		err := errors.Wrap(entities.ErrInternal, "command result is nil")
		slog.Error("command result is nil", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	user, ok := res.Payload.(*entities.User)
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "cast command result failure")
		slog.Error("cast command result failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	userResponse := &authv1.UserInfoResponse{
		User: &authv1.UserInfo{
			Id:       user.ID,
			Username: user.Username,
			Fullname: user.FullName,
			Rights:   user.Rights,
			Contacts: user.Contacts,
			GroupId:  user.GroupID,
		},
	}

	return userResponse, nil
}

func (a *AuthService) GetGroupTitleByID(ctx context.Context, req *authv1.GetGroupTitleByIDRequest,
) (*authv1.GroupResponse, error) {
	slog.Info("GetGroupTitleByID started")
	ctx, span, cancel := tracer.Start(ctx, "GetGroupTitleByIDGRPCHandlerSpan")
	defer cancel()

	res, err := a.factory.NewGetGroupTitleByIDCommand(req.GetGroupId()).Exec(ctx)
	if err != nil {
		err = errors.Wrap(err, "GetGroupTitleByIDCommand execution failed")
		slog.Error("GetGroupTitleByIDCommand execution failed", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	if res == nil {
		err := errors.Wrap(entities.ErrInternal, "command result is nil")
		slog.Error("command result is nil", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	title, ok := res.Payload.(string)
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "cast command result failure")
		slog.Error("cast command result failure", "error", err.Error())
		span.SetError(err)
		return nil, commandStatus(err)
	}

	groupResponse := &authv1.GroupResponse{
		Group: &authv1.Group{
			Id:   req.GetGroupId(),
			Name: title,
		},
	}

	return groupResponse, nil
}

type ServerOption func(*AuthService)

func WithFactory(factory cases.CommandFactory) ServerOption {
	return func(a *AuthService) {
		a.factory = factory
	}
}

func New(opts ...ServerOption) (*AuthService, error) {
	a := &AuthService{}

	for _, opt := range opts {
		opt(a)
	}

	if a.factory == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "factory not set")
	}

	return a, nil
}

// Register binds AuthService onto a toolkit/pkg/port/grpc.Port via
// grpcport.WithRegister.
func (a *AuthService) Register(server *grpc.Server) {
	authv1.RegisterAuthServiceServer(server, a)
}

// ServerOptions returns the grpc.ServerOption set (tracing interceptor)
// expected by toolkit/pkg/port/grpc.Port via grpcport.WithServerOptions.
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.UnaryInterceptor(tracer.UnaryServerInterceptor()),
	}
}
