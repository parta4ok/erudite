package public

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"

	"github.com/go-chi/chi"
	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/port/http/httperr"
	"github.com/parta4ok/kvs/question/pkg/dto"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
	httpport "github.com/parta4ok/kvs/toolkit/pkg/port/http"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

const (
	PortType = "http_public_question"

	basePath                 = "/kvs/v1"
	topicsPath               = "/topics"
	startSessionPath         = "/start_session"
	completeSessionPath      = "/complete_session"
	allCompletedSessionsPath = "/completed_sessions"

	defaultDailySessionLimit = 1
	unlimitedSessionLimit    = 999_999
)

type Server struct {
	service      Service
	sessionLimit int
}

type ServerOption func(*Server)

func WithService(srv Service) ServerOption {
	return func(s *Server) {
		s.service = srv
	}
}

func WithCustomDailySessionLimit(limit int) ServerOption {
	return func(s *Server) {
		s.sessionLimit = limit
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

	if serv.sessionLimit == 0 {
		serv.sessionLimit = defaultDailySessionLimit
	}

	return serv, nil
}

func (s *Server) Routes() []httpport.Route {
	return []httpport.Route{
		{
			Method:  http.MethodGet,
			Pattern: basePath + topicsPath,
			Handler: s.GetTopics,
		},
		{
			Method:  http.MethodGet,
			Pattern: basePath + allCompletedSessionsPath,
			Handler: s.GetAllCompletedUserSessions,
		},
		{
			Method:  http.MethodPost,
			Pattern: basePath + startSessionPath,
			Handler: s.StartSession,
		},
		{
			Method:  http.MethodPost,
			Pattern: basePath + "/{session_id}" + completeSessionPath,
			Handler: s.CompleteSession,
		},
	}
}

// Get lists of all existing topics
//
// @Summary      Get all topics
// @Description  Retrieves a list of all available topics in the system
// @Accept       json
// @Produce      json
// @Security     ApiKeyAuth
// @Param        Authorization header string true "Bearer {token}"
// @Success      200  {object}  dto.TopicsDTO  "Successfully retrieved list of topics"
// @Failure      400  {object}  httpx.ErrorResponse   "Invalid request parameters"
// @Failure      401  {object}  httpx.ErrorResponse   "Unauthorized"
// @Failure      404  {object}  httpx.ErrorResponse   "No topics found"
// @Failure      500  {object}  httpx.ErrorResponse   "Internal server error"
// @Router       /topics [get]
func (s *Server) GetTopics(resp http.ResponseWriter, req *http.Request) {
	slog.Info("GetTopics started")
	resp.Header().Set("Content-Type", "application/json")
	ctx, span, cancel := tracer.Start(req.Context(), "GetTopicsHandlerSpan")
	defer cancel()

	topics, err := s.service.ShowTopics(ctx)
	if err != nil {
		slog.Error("ShowTopics failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	topicsDTO := &dto.TopicsDTO{Topics: topics}

	data, err := json.Marshal(topicsDTO)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "marshal failure: %v", err)
		slog.Error("marshal failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	resp.WriteHeader(http.StatusOK)
	if _, err = resp.Write(data); err != nil {
		err := errors.Wrapf(entities.ErrInternal, "write data to response failure: %v", err)
		slog.Error("write data to response failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}
}

// StartSession creates a new testing session for user with selected topics
//
// @Summary      Create new session
// @Description  Starts a new testing session with questions from selected topics
// @Accept       json
// @Produce      json
// @Security     ApiKeyAuth
// @Param        Authorization header string true "Bearer {token}"
// @Param        request body dto.TopicsDTO true "Selected topics"
// @Success      201 {object} dto.SessionDTO "Successfully created session"
// @Failure      400 {object} httpx.ErrorResponse "Invalid parameters"
// @Failure      401 {object} httpx.ErrorResponse "Unauthorized"
// @Failure      403 {object} httpx.ErrorResponse "Forbidden"
// @Failure      404 {object} httpx.ErrorResponse "Topics not found"
// @Failure      422 {object} httpx.ErrorResponse "Unprocessable entity"
// @Failure      500 {object} httpx.ErrorResponse "Internal server error"
// @Router       /start_session [post]
//
//nolint:funlen //ok
func (s *Server) StartSession(resp http.ResponseWriter, req *http.Request) {
	slog.Info("StartSession started")
	ctx, span, cancel := tracer.Start(req.Context(), "StartSessionHandlerSpan")
	defer cancel()

	limit := s.sessionLimit
	if claims, ok := req.Context().Value(accessor.UserClaims).(*accessor.Claims); ok &&
		slices.Contains(claims.Rights, accessor.RightUnlimitedSessions) {
		limit = unlimitedSessionLimit
	}

	resp.Header().Set("Content-Type", "application/json")

	userID, ok := accessor.Subject(req.Context())
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "subject missing in context")
		slog.Error("subject missing in context", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	var topicsDTO dto.TopicsDTO
	if err := json.NewDecoder(req.Body).Decode(&topicsDTO); err != nil {
		err := errors.Wrapf(entities.ErrInvalidParam, "decode req body to topicsDTO failure: %v", err)
		slog.Error("decode req body to topicsDTO failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	sessionID, questions, err := s.service.CreateSession(ctx, userID, topicsDTO.Topics, limit)
	if err != nil {
		err := errors.Wrap(err, "CreateSession failure")
		slog.Error("CreateSession failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	questionsDTO := make([]dto.QuestionDTO, 0, len(questions))
	for _, question := range questions {
		questionsDTO = append(questionsDTO, dto.QuestionDTO{
			ID:           question.ID(),
			QuestionType: question.Type().String(),
			Topic:        question.Topic(),
			Subject:      question.Subject(),
			Variants:     question.Variants(),
		})
	}

	sessionDTO := dto.SessionDTO{
		SessionID: sessionID,
		Topics:    topicsDTO.Topics,
		Questions: questionsDTO,
	}

	data, err := json.Marshal(sessionDTO)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "marshal failure: %v", err)
		slog.Error("marshal failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	resp.WriteHeader(http.StatusCreated)
	if _, err = resp.Write(data); err != nil {
		err := errors.Wrapf(entities.ErrInternal, "write data to response failure: %v", err)
		slog.Error("write data to response failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}
}

// CompleteSession completes a testing session with user answers
//
// @Summary      Complete session
// @Description  Completes a testing session by submitting user answers and returns session result
// @Accept       json
// @Produce      json
// @Security     ApiKeyAuth
// @Param        Authorization header string true "Bearer {token}"
// @Param        session_id path int true "Session ID"
// @Param        request body dto.UserAnswersListDTO true "User answers"
// @Success      200 {object} dto.SessionResultDTO "Successfully completed session"
// @Failure      400 {object} httpx.ErrorResponse "Invalid parameters"
// @Failure      401 {object} httpx.ErrorResponse "Unauthorized"
// @Failure      403 {object} httpx.ErrorResponse "Forbidden"
// @Failure      404 {object} httpx.ErrorResponse "Session not found"
// @Failure      409 {object} httpx.ErrorResponse "Conflict"
// @Failure      422 {object} httpx.ErrorResponse "Unprocessable entity"
// @Failure      500 {object} httpx.ErrorResponse "Internal server error"
// @Router       /{session_id}/complete_session [post]
//
//nolint:funlen //ok
func (s *Server) CompleteSession(resp http.ResponseWriter, req *http.Request) {
	slog.Info("CompleteSession started")
	ctx, span, cancel := tracer.Start(req.Context(), "CompleteSessionHandlerSpan")
	defer cancel()

	resp.Header().Set("Content-Type", "application/json")

	sessionID := chi.URLParam(req, "session_id")

	if sessionID == "" {
		err := errors.Wrap(entities.ErrInvalidParam, "sessionID invalid")
		slog.Error("sessionID invalid", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	var userAnswersListDTO dto.UserAnswersListDTO
	if err := json.NewDecoder(req.Body).Decode(&userAnswersListDTO); err != nil {
		err := errors.Wrapf(entities.ErrInvalidParam,
			"decode request body to userAnswersListDTO failure: %v", err)
		slog.Error("decode request body to userAnswersListDTO failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	userAnswers := make([]*entities.UserAnswer, 0, len(userAnswersListDTO.AnswersList))
	for _, answerDTO := range userAnswersListDTO.AnswersList {
		userAnswer, err := entities.NewUserAnswer(answerDTO.QuestionID, answerDTO.Answers)
		if err != nil {
			err = errors.Wrap(err, "create user answer failure")
			slog.Error("create user answer failure", "error", err.Error())
			span.SetError(err)
			httpx.Error(resp, err, httperr.StatusMap)
			return
		}
		userAnswers = append(userAnswers, userAnswer)
	}

	requesterID, ok := accessor.Subject(req.Context())
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "subject missing in context")
		slog.Error("subject missing in context", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	sessionResult, err := s.service.CompleteSession(ctx, sessionID, requesterID, userAnswers)
	if err != nil {
		err := errors.Wrap(err, "CompleteSession failure")
		slog.Error("CompleteSession failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	resultDTO := dto.SessionResultDTO{
		IsSuccess: sessionResult.Status == entities.StatusPassed,
		Grade:     sessionResult.GradeText(),
	}

	data, err := json.Marshal(resultDTO)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "marshal failure: %v", err)
		slog.Error("marshal failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	resp.WriteHeader(http.StatusOK)
	if _, err = resp.Write(data); err != nil {
		err := errors.Wrapf(entities.ErrInternal, "write data to response failure: %v", err)
		slog.Error("write data to response failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	slog.Info("CompleteSession completed successfully")
}

// GetAllCompletedUserSessions returns detailed information about all completed sessions for a user.
//
// @Summary      Get all completed sessions for a user
// @Description  Returns detailed list of all completed sessions for the user with the specified id.
// @Accept       json
// @Produce      json
// @Security     ApiKeyAuth
// @Param        Authorization header string true "Bearer {token}"
// @Success      200 {object} dto.CompletedSessionsResponseListDTO "List of completed sessions"
// @Failure      401 {object} httpx.ErrorResponse "Unauthorized"
// @Failure      404 {object} httpx.ErrorResponse "No completed sessions found"
// @Failure      500 {object} httpx.ErrorResponse "Internal server error"
// @Router       /completed_sessions [get]
//
// //nolint:funlen //ok
func (s *Server) GetAllCompletedUserSessions(resp http.ResponseWriter, req *http.Request) {
	slog.Info("GetAllCompletedUserSessions started")
	ctx, span, cancel := tracer.Start(req.Context(),
		"GetAllCompletedUserSessionsHandlerSpan")
	defer cancel()

	resp.Header().Set("Content-Type", "application/json")

	userID, ok := accessor.Subject(req.Context())
	if !ok {
		err := errors.Wrap(entities.ErrInternal, "subject missing in context")
		slog.Error("subject missing in context", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	sessions, err := s.service.GetAllCompletedUserSessions(ctx, userID)
	if err != nil {
		err := errors.Wrap(err, "GetAllCompletedUserSessions failure")
		slog.Error("GetAllCompletedUserSessions failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	sessionsListDTO := dto.CompletedSessionsResponseListDTO{
		CompletedSessions: make([]dto.CompletedSessionResponseDTO, 0, len(sessions)),
	}
	for _, session := range sessions {
		sessionInfo, err := s.extractDataFromCompleteSession(*session)
		if err != nil {
			err = errors.Wrap(err, "extractDataFromCompleteSession failure")
			slog.Error("extractDataFromCompleteSession failure", "error", err.Error())
			span.SetError(err)
			httpx.Error(resp, err, httperr.StatusMap)
			return
		}

		sessionsListDTO.CompletedSessions = append(sessionsListDTO.CompletedSessions, sessionInfo)
	}

	data, err := json.Marshal(sessionsListDTO)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "marshal failure: %v", err)
		slog.Error("marshal failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	resp.WriteHeader(http.StatusOK)
	if _, err = resp.Write(data); err != nil {
		err := errors.Wrapf(entities.ErrInternal, "write data to response failure: %v", err)
		slog.Error("write data to response failure", "error", err.Error())
		span.SetError(err)
		httpx.Error(resp, err, httperr.StatusMap)
		return
	}

	slog.Info("CompleteSession completed successfully")
}

func (s *Server) extractDataFromCompleteSession(session entities.Session) (
	dto.CompletedSessionResponseDTO, error) {
	var completeSessionDTO dto.CompletedSessionResponseDTO

	startedAt, err := session.GetStartedAt()
	if err != nil {
		return completeSessionDTO, err
	}

	topics := session.GetTopics()

	answers, err := session.GetUserAnswers()
	if err != nil {
		return completeSessionDTO, err
	}

	questions, err := session.GetQuestions()
	if err != nil {
		return completeSessionDTO, err
	}

	questionsMap := make(map[string]entities.Question, len(questions))
	for _, question := range questions {
		questionsMap[question.ID()] = question
	}

	answersList := s.buildAnswersList(answers, questionsMap)

	isExpired, err := session.IsExpired()
	if err != nil {
		return completeSessionDTO, err
	}

	result, err := session.GetSessionResult()
	if err != nil {
		return completeSessionDTO, err
	}

	resultDTO := dto.SessionResultDTO{
		IsSuccess: result.Status == entities.StatusPassed,
		Grade:     result.GradeText(),
	}

	completeSessionDTO.StartedAt = startedAt
	completeSessionDTO.Topics = topics
	completeSessionDTO.UserAnswers = answersList
	completeSessionDTO.IsExpired = isExpired
	completeSessionDTO.SessionResult = resultDTO

	return completeSessionDTO, nil
}

func (s *Server) buildAnswersList(answers []*entities.UserAnswer,
	questionsMap map[string]entities.Question) dto.UserAnswersListDTO {
	answersList := dto.UserAnswersListDTO{
		AnswersList: make([]dto.UserAnswerDTO, 0, len(answers)),
	}

	for _, answer := range answers {
		// Ответ с id вне загруженных вопросов может быть сохранён: SetUserAnswer не валидирует id.
		question, ok := questionsMap[answer.GetQuestionID()]
		if !ok {
			slog.Warn("completed session answer references a question missing "+
				"from the session, skipping", "question_id", answer.GetQuestionID())
			continue
		}

		answersList.AnswersList = append(answersList.AnswersList, dto.UserAnswerDTO{
			QuestionID:      answer.GetQuestionID(),
			QuestionSubject: question.Subject(),
			Answers:         answer.GetSelections(),
		})
	}

	return answersList
}
