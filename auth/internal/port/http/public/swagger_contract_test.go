package public_test

import (
	"testing"

	casetestdata "github.com/parta4ok/kvs/auth/internal/cases/testdata"
	public "github.com/parta4ok/kvs/auth/internal/port/http/public"
	"github.com/parta4ok/kvs/toolkit/pkg/port/http/swaggerassert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Спецификация auth — контрактный документ: пути равны Routes() публичного
// порта, иначе опубликованный контракт расходится с кодом (D8, пункт 6).
func TestAuthSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := public.New(public.WithFactory(casetestdata.NewMockCommandFactory(ctrl)))
	require.NoError(t, err)

	swaggerassert.AssertSpecMatchesServedRoutes(t,
		"api/http/v1/auth/swagger.json", "auth public", "swag_gen_auth", srv.Routes())
}
