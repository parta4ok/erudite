package public_test

import (
	"testing"

	"github.com/parta4ok/kvs/reporting/internal/port/http/public"
	"github.com/parta4ok/kvs/reporting/internal/port/testdata"
	"github.com/parta4ok/kvs/toolkit/pkg/port/http/swaggerassert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Спецификация reporting — контрактный документ: пути равны Routes()
// публичного порта, иначе опубликованный контракт расходится с кодом
// (D8, пункт 6).
func TestReportingSwaggerSpecMatchesServedRoutes(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	srv, err := public.New(public.WithService(testdata.NewMockService(ctrl)))
	require.NoError(t, err)

	swaggerassert.AssertSpecMatchesServedRoutes(t,
		"api/http/v1/reporting/public/swagger.json", "reporting public",
		"swag_gen_reporting_public", srv.Routes())
}
