package public_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/question/internal/port/http/public"
	"github.com/parta4ok/kvs/question/internal/port/http/public/testdata"
	"github.com/parta4ok/kvs/question/pkg/dto"
	"github.com/parta4ok/kvs/toolkit/pkg/accessor"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// question_id ответа, которого нет среди вопросов завершённой сессии.
const danglingQuestionID = "q-ghost"

func newSingleQuestion(t *testing.T, id, subject string) entities.Question {
	t.Helper()

	question, err := (&entities.QuestionFactory{}).NewQuestion(id,
		entities.SingleSelection, "go-basics", subject,
		[]string{"variant-1", "variant-2"}, []string{"variant-1"})
	require.NoError(t, err)

	return question
}

func newUserAnswer(t *testing.T, questionID, selection string) *entities.UserAnswer {
	t.Helper()

	answer, err := entities.NewUserAnswer(questionID, []string{selection})
	require.NoError(t, err)

	return answer
}

func completedSession(t *testing.T, sessionID string, questions map[string]entities.Question,
	answers []*entities.UserAnswer, isExpired bool) *entities.Session {
	t.Helper()

	state := entities.NewCompletedSessionState(questions, nil, answers,
		time.Now().UTC().Add(-time.Hour), isExpired)

	return entities.NewSessionWithCustomState(sessionID, "user-1",
		[]string{"go-basics"}, state)
}

func completedSessionsRequest(userID string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/kvs/v1/completed_sessions", nil)

	return req.WithContext(context.WithValue(req.Context(), accessor.UserClaims,
		&accessor.Claims{Subject: userID}))
}

func hasWarnAbout(logOutput, substr string) bool {
	for _, line := range strings.Split(logOutput, "\n") {
		if strings.Contains(line, `"level":"WARN"`) && strings.Contains(line, substr) {
			return true
		}
	}

	return false
}

// study_platform-iu1: ответ с question_id, которого нет среди вопросов
// завершённой сессии, роняет GET /completed_sessions паникой на nil-интерфейсе
// (extractDataFromCompleteSession), соединение обрывается без ответа. Ожидание:
// обработчик не паникует, список возвращается (200), «висящий» ответ пропущен,
// в журнал уходит предупреждение; сессии без таких ответов — как прежде.
//
// Такая сессия сохраняется двумя путями: ActiveSessionState.SetUserAnswer не
// проверяет question_id, а GetSessionResult для истёкшей сессии возвращает
// результат без валидации (processingResult) — ответ с чужим id сохраняется;
// либо вопрос удалён из банка, и recoverSession не возвращает его по id.
// Соглашение complete_session (CompletedSessionState.processingResult —
// ErrInvalidParam по чужому id) относится к подсчёту результата неистёкшей
// сессии и здесь не затрагивается: для отчёта «висящий» ответ пропускается.
func TestGetAllCompletedUserSessions_DanglingAnswer(t *testing.T) {
	// Обработчик пишет через slog по умолчанию — перехватываем записи в буфер,
	// после теста возвращаем прежний логгер.
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	cleanSession := completedSession(t, "sess-clean",
		map[string]entities.Question{
			"q-1": newSingleQuestion(t, "q-1", "What is GOROOT?"),
			"q-2": newSingleQuestion(t, "q-2", "What is GOPATH?"),
		},
		[]*entities.UserAnswer{
			newUserAnswer(t, "q-1", "variant-1"),
			newUserAnswer(t, "q-2", "variant-1"),
		}, false)

	danglingSession := completedSession(t, "sess-dangling",
		map[string]entities.Question{"q-1": newSingleQuestion(t, "q-1", "What is GOROOT?")},
		[]*entities.UserAnswer{
			newUserAnswer(t, "q-1", "variant-1"),
			newUserAnswer(t, danglingQuestionID, "variant-1"),
		}, true)

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetAllCompletedUserSessions(gomock.Any(), "user-1").
		Return([]*entities.Session{cleanSession, danglingSession}, nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	resp := httptest.NewRecorder()
	req := completedSessionsRequest("user-1")

	panicVal := func() (p any) {
		defer func() { p = recover() }()
		srv.GetAllCompletedUserSessions(resp, req)
		return nil
	}()
	if panicVal != nil {
		t.Fatalf("GET /completed_sessions panicked on an answer with a missing "+
			"question_id (%s): %v", danglingQuestionID, panicVal)
	}

	require.Equal(t, http.StatusOK, resp.Code, "body: %s", resp.Body.String())

	var body dto.CompletedSessionsResponseListDTO
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Len(t, body.CompletedSessions, 2)

	clean := body.CompletedSessions[0]
	require.Len(t, clean.UserAnswers.AnswersList, 2)
	require.Equal(t, "q-1", clean.UserAnswers.AnswersList[0].QuestionID)
	require.Equal(t, "q-2", clean.UserAnswers.AnswersList[1].QuestionID)

	dangling := body.CompletedSessions[1]
	require.Len(t, dangling.UserAnswers.AnswersList, 1,
		"the answer to the missing question must be skipped")
	require.Equal(t, "q-1", dangling.UserAnswers.AnswersList[0].QuestionID)
	require.NotContains(t, resp.Body.String(), danglingQuestionID)

	require.True(t, hasWarnAbout(logBuf.String(), danglingQuestionID),
		"expected a WARN record about the missing question %q, log:\n%s",
		danglingQuestionID, logBuf.String())
}

// Охрана: сессии без «висящих» ответов отображаются как прежде — фикс не
// меняет форму ответа.
func TestGetAllCompletedUserSessions_RegularSessions(t *testing.T) {
	session := completedSession(t, "sess-regular",
		map[string]entities.Question{
			"q-1": newSingleQuestion(t, "q-1", "What is GOROOT?"),
			"q-2": newSingleQuestion(t, "q-2", "What is GOPATH?"),
		},
		[]*entities.UserAnswer{
			newUserAnswer(t, "q-1", "variant-1"),
			newUserAnswer(t, "q-2", "variant-1"),
		}, false)

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	service := testdata.NewMockService(ctrl)
	service.EXPECT().GetAllCompletedUserSessions(gomock.Any(), "user-1").
		Return([]*entities.Session{session}, nil)

	srv, err := public.New(public.WithService(service))
	require.NoError(t, err)

	resp := httptest.NewRecorder()
	srv.GetAllCompletedUserSessions(resp, completedSessionsRequest("user-1"))

	require.Equal(t, http.StatusOK, resp.Code, "body: %s", resp.Body.String())

	var body dto.CompletedSessionsResponseListDTO
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Len(t, body.CompletedSessions, 1)

	got := body.CompletedSessions[0]
	require.Equal(t, []string{"go-basics"}, got.Topics)
	require.False(t, got.IsExpired)
	require.Len(t, got.UserAnswers.AnswersList, 2)
	require.Equal(t, dto.UserAnswerDTO{
		QuestionID:      "q-1",
		QuestionSubject: "What is GOROOT?",
		Answers:         []string{"variant-1"},
	}, got.UserAnswers.AnswersList[0])
	require.Equal(t, dto.UserAnswerDTO{
		QuestionID:      "q-2",
		QuestionSubject: "What is GOPATH?",
		Answers:         []string{"variant-1"},
	}, got.UserAnswers.AnswersList[1])
	require.True(t, got.SessionResult.IsSuccess)
}
