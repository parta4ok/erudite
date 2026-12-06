package introspector_test

import (
	"context"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/parta4ok/kvs/auth/internal/adapter/introspector"
	"github.com/parta4ok/kvs/auth/internal/entities"
	entitiestestdata "github.com/parta4ok/kvs/auth/internal/entities/testdata"
	porttestdata "github.com/parta4ok/kvs/auth/internal/port/testdata"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/middleware"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestCommandIntrospector_New(t *testing.T) {
	t.Parallel()

	introspector, err := introspector.NewCommandIntrospector(nil)
	require.ErrorIs(t, err, entities.ErrInvalidParam)
	require.Nil(t, introspector)
}

func TestCommandIntrospector_Introspect(t *testing.T) {
	t.Parallel()

	claims := &entities.UserClaims{
		Username: "user",
		Issuer:   "erudite",
		Audience: []string{"students"},
		Subject:  "1",
		Rights:   []string{"admin"},
		GroupID:  "42",
	}

	tests := []struct {
		name      string
		execErr   error
		payload   interface{}
		wantErr   error
		wantClaim *accessor.Claims
	}{
		{
			name:    "invalid jwt maps to unauthorized",
			execErr: errors.Wrap(entities.ErrInvalidJWT, "jwt parse failure"),
			wantErr: middleware.ErrUnauthorized,
		},
		{
			name:    "user not found maps to unauthorized",
			execErr: errors.Wrap(entities.ErrNotFound, "user not found"),
			wantErr: middleware.ErrUnauthorized,
		},
		{
			name:    "storage failure maps to internal",
			execErr: errors.New("db down"),
			wantErr: entities.ErrInternal,
		},
		{
			name:    "unexpected payload maps to internal",
			payload: "not-claims",
			wantErr: entities.ErrInternal,
		},
		{
			name:      "success maps claims",
			payload:   claims,
			wantClaim: &accessor.Claims{Username: "user", Issuer: "erudite", Audience: []string{"students"}, Subject: "1", Rights: []string{"admin"}, GroupID: "42"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			ctrl := gomock.NewController(it)
			it.Cleanup(ctrl.Finish)

			factory := porttestdata.NewMockCommandFactory(ctrl)
			command := entitiestestdata.NewMockCommand(ctrl)

			command.EXPECT().Exec(gomock.Any()).Return(&entities.CommandResult{
				Success: true,
				Payload: tc.payload,
			}, tc.execErr)

			factory.EXPECT().NewIntrospectedCommand("token").Return(command)

			svc, err := introspector.NewCommandIntrospector(factory)
			require.NoError(it, err)

			got, err := svc.Introspect(context.Background(), "token")

			if tc.wantErr != nil {
				require.ErrorIs(it, err, tc.wantErr)
				require.Nil(it, got)
				return
			}

			require.NoError(it, err)
			require.Equal(it, tc.wantClaim, got)
		})
	}
}
