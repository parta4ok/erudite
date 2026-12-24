package public_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi"
	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/port/http/public"
	"github.com/parta4ok/kvs/question/internal/port/http/public/testdata"
	"github.com/parta4ok/kvs/question/pkg/dto"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// QHA «Форма результата сессии в HTTP»: публичный ответ прежний — is_success и grade
// вычисляются из Status/Score домена. «Сданная сессия»: is_success true, grade с двумя
// знаками.
func TestServer_CompleteSession_PassedResult(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().CompleteSession(gomock.Any(), "sess-1", "user-1", gomock.Any()).
		Return(&entities.SessionResult{
			Status: entities.StatusPassed,
			Score:  75,
		}, nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Post(completeSessionPattern, srv.CompleteSession)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSessionRequest(t,
		`{"user_answers":[{"question_id":"q-1","answers":["variant-1"]}]}`))

	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	var result dto.SessionResultDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.True(t, result.IsSuccess)
	require.Equal(t, "75.00 percents", result.Grade)
}

// QHA «Форма результата сессии в HTTP»: «Истёкшая сессия» — is_success false,
// grade "session expired".
func TestServer_CompleteSession_ExpiredResult(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().CompleteSession(gomock.Any(), "sess-1", "user-1", gomock.Any()).
		Return(&entities.SessionResult{Status: entities.StatusExpired}, nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	router := chi.NewRouter()
	router.Post(completeSessionPattern, srv.CompleteSession)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSessionRequest(t,
		`{"user_answers":[{"question_id":"q-1","answers":["variant-1"]}]}`))

	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	var result dto.SessionResultDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.False(t, result.IsSuccess)
	require.Equal(t, "session expired", result.Grade)
}

// Тот же регресс для GET /completed_sessions: результат сессии пересобирается из
// вопросов и ответов, форма полей прежняя.
func TestGetAllCompletedUserSessions_SessionResultForm(t *testing.T) {
	t.Parallel()

	passedSession := completedSession(t, "sess-passed",
		map[string]entities.Question{
			"q-1": newSingleQuestion(t, "q-1", "Что такое GOROOT?"),
			"q-2": newSingleQuestion(t, "q-2", "Что такое GOPATH?"),
			"q-3": newSingleQuestion(t, "q-3", "Что такое go.mod?"),
			"q-4": newSingleQuestion(t, "q-4", "Что такое go.sum?"),
		},
		[]*entities.UserAnswer{
			newUserAnswer(t, "q-1", "variant-1"),
			newUserAnswer(t, "q-2", "variant-1"),
			newUserAnswer(t, "q-3", "variant-1"),
			newUserAnswer(t, "q-4", "variant-2"),
		}, false)

	expiredSession := completedSession(t, "sess-expired",
		map[string]entities.Question{
			"q-1": newSingleQuestion(t, "q-1", "Что такое GOROOT?"),
			"q-2": newSingleQuestion(t, "q-2", "Что такое GOPATH?"),
		},
		[]*entities.UserAnswer{
			newUserAnswer(t, "q-1", "variant-1"),
			newUserAnswer(t, "q-2", "variant-1"),
		}, true)

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetAllCompletedUserSessions(gomock.Any(), "user-1").
		Return([]*entities.Session{passedSession, expiredSession}, nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	srv.GetAllCompletedUserSessions(rec, completedSessionsRequest("user-1"))

	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	var body dto.CompletedSessionsResponseListDTO
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.CompletedSessions, 2)

	require.Equal(t, dto.SessionResultDTO{
		IsSuccess: true,
		Grade:     "75.00 percents",
	}, body.CompletedSessions[0].SessionResult)
	require.Equal(t, dto.SessionResultDTO{
		IsSuccess: false,
		Grade:     "session expired",
	}, body.CompletedSessions[1].SessionResult)
}
