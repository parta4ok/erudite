package accessor_test

import (
	"context"
	"testing"

	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/stretchr/testify/require"
)

func TestSubject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		ctx         context.Context
		wantSubject string
		wantOK      bool
	}{
		{
			name:        "claims present",
			ctx:         context.WithValue(context.Background(), accessor.UserClaims, &accessor.Claims{Subject: "42"}),
			wantSubject: "42",
			wantOK:      true,
		},
		{
			name:   "claims missing",
			ctx:    context.Background(),
			wantOK: false,
		},
		{
			name:        "empty subject",
			ctx:         context.WithValue(context.Background(), accessor.UserClaims, &accessor.Claims{}),
			wantSubject: "",
			wantOK:      false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			subject, ok := accessor.Subject(tc.ctx)

			require.Equal(it, tc.wantSubject, subject)
			require.Equal(it, tc.wantOK, ok)
		})
	}
}
