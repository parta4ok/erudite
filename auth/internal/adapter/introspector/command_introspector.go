package introspector

import (
	"context"

	"github.com/parta4ok/kvs/auth/internal/cases"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/middleware"
	"github.com/pkg/errors"
)

var (
	_ middleware.Introspector = (*CommandIntrospector)(nil)
)

type CommandIntrospector struct {
	factory cases.CommandFactory
}

func NewCommandIntrospector(factory cases.CommandFactory) (*CommandIntrospector, error) {
	if factory == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "factory not set")
	}

	return &CommandIntrospector{factory: factory}, nil
}

func (introspector *CommandIntrospector) Introspect(ctx context.Context, token string,
) (*accessor.Claims, error) {
	res, err := introspector.factory.NewIntrospectCommand(token).Exec(ctx)
	if err != nil {
		if errors.Is(err, entities.ErrInvalidJWT) ||
			errors.Is(err, entities.ErrNotFound) {
			return nil, errors.Wrap(middleware.ErrUnauthorized, "introspect")
		}
		return nil, errors.Wrap(entities.ErrInternal, "introspect")
	}

	claims, ok := res.Payload.(*entities.UserClaims)
	if !ok {
		return nil, errors.Wrap(entities.ErrInternal, "assert claims failure")
	}

	return &accessor.Claims{
		Username: claims.Username,
		Issuer:   claims.Issuer,
		Subject:  claims.Subject,
		Audience: claims.Audience,
		Rights:   claims.Rights,
		GroupID:  claims.GroupID,
	}, nil
}
