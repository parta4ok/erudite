package public

import (
	"log/slog"
	"net/http"

	"github.com/parta4ok/kvs/reporting/internal/entities"
	port "github.com/parta4ok/kvs/reporting/internal/port"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	httpport "github.com/parta4ok/kvs/toolkit/pkg/port/http"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

const (
	PortType = "http_public_reporting"

	basePath     = "/reporting/v1"
	passedTopics = "/passed-topics"
)

type Server struct {
	service port.Service
}

// statusMap — достижимые из HTTP строки таблицы reporting «sentinel-ошибка → код».
var statusMap = httpx.StatusMap{
	{Err: entities.ErrForbidden, Status: http.StatusForbidden},
	{Err: entities.ErrServiceUnavailable, Status: http.StatusServiceUnavailable},
}

type ServerOption func(*Server)

func WithService(srv port.Service) ServerOption {
	return func(s *Server) {
		s.service = srv
	}
}

func (s *Server) setOption(opts ...ServerOption) {
	for _, opt := range opts {
		opt(s)
	}
}

func New(opts ...ServerOption) (*Server, error) {
	serv := &Server{}

	serv.setOption(opts...)

	if serv.service == nil {
		err := errors.Wrap(entities.ErrInternal, "service not set")
		slog.Error("service not set", "error", err.Error())
		return nil, err
	}

	return serv, nil
}

func (s *Server) Routes() []httpport.Route {
	return []httpport.Route{
		{
			Method:  http.MethodGet,
			Pattern: basePath + passedTopics,
			Handler: s.GetPassedTopics,
			Rights:  []string{accessor.RightGetReport},
		},
	}
}

// Get report about passed topics
//
// @Summary      Get report about passed topics
// @Description  Retrieves a report about passed topics of mentor groups
// @Accept       json
// @Produce      json
// @Security     ApiKeyAuth
// @Param        Authorization header string true "Bearer {token}"
// @Success      202  "Report request accepted, empty body"
// @Failure      401  {object}  httpx.ErrorResponse   "Unauthorized"
// @Failure      403  {object}  httpx.ErrorResponse   "Forbidden"
// @Failure      500  {object}  httpx.ErrorResponse   "Internal server error"
// @Failure      503  {object}  httpx.ErrorResponse   "Service unavailable"
// @Router       /passed-topics [get]
func (s *Server) GetPassedTopics(resp http.ResponseWriter, req *http.Request) {
	ctx, span, cancel := tracer.Start(req.Context(), "GetPassedTopicsHandlerSpan")
	defer cancel()

	slog.Info("GetPassedTopics started")

	mentorID, ok := accessor.Subject(req.Context())
	if !ok || mentorID == "" {
		err := errors.Wrap(entities.ErrForbidden, "subject missing in token")
		slog.Error("subject missing in token", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, statusMap)
		return
	}

	if err := s.service.GetPassedTopicsByGroups(ctx, mentorID); err != nil {
		slog.Error("GetPassedTopicsByGroups failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, statusMap)
		return
	}

	resp.WriteHeader(http.StatusAccepted)
}
