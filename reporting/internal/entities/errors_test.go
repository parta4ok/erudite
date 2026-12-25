package entities_test

import (
	"testing"

	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

// RD «Окончательные исходы события»: правило домена — окончательные ошибки
// перечислены, любая иная ошибка временная (повтор не теряет данные).
func TestIsFinal(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "not found", err: entities.ErrNotFound, want: true},
		{name: "invalid param", err: entities.ErrInvalidParam, want: true},
		{name: "internal", err: entities.ErrInternal, want: false},
		{name: "forbidden", err: entities.ErrForbidden, want: false},
		{name: "service unavailable", err: entities.ErrServiceUnavailable, want: false},
		{name: "reporting service stopped", err: entities.ErrReportingServiceStopped, want: false},
		{name: "wrapped not found", err: errors.Wrap(entities.ErrNotFound, "get group title"), want: true},
		{name: "wrapped invalid param", err: errors.Wrap(entities.ErrInvalidParam, "domain validation"), want: true},
		{name: "wrapped internal", err: errors.Wrap(entities.ErrInternal, "auth failure"), want: false},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tc.want, entities.IsFinal(tc.err))
		})
	}
}
