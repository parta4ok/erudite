package cases_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/cases/testdata"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	entitiesTestdata "github.com/parta4ok/kvs/reporting/internal/entities/testdata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	// studentID — студент задачи, которая проверяется тестом.
	studentID = "student-id"
	// nextStudentID — маркерная задача: её отчёт подтверждает, что воркер продолжил работу.
	nextStudentID = "next-student-id"

	authFailureMessage = "get linked users failure"
)

// lockedBuffer: лог пишут горутины воркера и обработчика ошибок.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()

	logs := &lockedBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return logs
}

// hasLogRecord сообщает, есть ли в логе запись, содержащая все подстроки wants.
func hasLogRecord(logs string, wants ...string) bool {
	for _, record := range strings.Split(logs, "\n") {
		found := true

		for _, want := range wants {
			if !strings.Contains(record, want) {
				found = false
				break
			}
		}

		if found {
			return true
		}
	}

	return false
}

// newDeliveryTestService возвращает сервис с одним воркером (задачи выполняются по порядку)
// и моками, настроенными на корректный отчёт сессии студента nextStudentID; delivered
// закрывается, когда этот отчёт отправлен. Ожидания проверяемой задачи задаёт тест.
func newDeliveryTestService(t *testing.T) (
	*cases.ReportingService, *testdata.MockAuthClient, <-chan struct{},
) {
	t.Helper()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	broker := testdata.NewMockMessageBroker(ctrl)
	authClient := testdata.NewMockAuthClient(ctrl)
	questionClient := testdata.NewMockQuestionClient(ctrl)
	representer := entitiesTestdata.NewMockRepresenter(ctrl)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), nextStudentID).Return(
		&entities.LinkedMentorAndStudent{
			Mentor:  &entities.User{ID: "mentor-id", Name: "mentor@kvs.ru", Fullname: "Mentor"},
			Student: &entities.User{ID: nextStudentID, Name: "next@kvs.ru", Fullname: "Next Student", GroupID: "group-id"},
		}, nil)
	authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-id").Return("Group 1", nil)
	representer.EXPECT().ConvertToFormat(gomock.Any(), gomock.Any()).Return([]byte("report"), nil)

	delivered := make(chan struct{}, 1)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, entities.Event) error {
			delivered <- struct{}{}
			return nil
		})

	service, err := cases.NewReportingService(
		broker, representer, "json", authClient, questionClient, 1, 10, time.Second*3,
	)
	require.NoError(t, err)
	t.Cleanup(func() { service.Stop() })

	return service, authClient, delivered
}

func awaitDelivered(t *testing.T, delivered <-chan struct{}) {
	t.Helper()

	select {
	case <-delivered:
	case <-time.After(5 * time.Second):
		require.Fail(t, "next task did not reach ReportEvent")
	}
}

func newSessionResult(t *testing.T, userID string) *entities.SessionResult {
	t.Helper()

	session, err := entities.NewSessionResult(
		userID,
		"Student Name",
		"Group 1",
		[]string{"topic1"},
		[]entities.Question{{QuestionID: "1", Subject: "question1"}},
		[]entities.Answer{{QuestionID: "1", Selections: []string{"answer1"}}},
		entities.SessionStatusPassed,
		85,
	)
	require.NoError(t, err)

	return session
}

func deliverSessions(t *testing.T, service *cases.ReportingService) {
	t.Helper()

	ctx := context.Background()
	require.NoError(t, service.DeliverySessionResult(ctx, newSessionResult(t, studentID)))
	require.NoError(t, service.DeliverySessionResult(ctx, newSessionResult(t, nextStudentID)))
}

func TestReportingService_DeliverySessionResult_StudentWithoutMentor(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	service, authClient, delivered := newDeliveryTestService(t)

	// Отчёт не формируется: вызовы после GetLinkedUsers не ожидаются.
	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).Return(nil, entities.ErrNotFound)

	deliverSessions(t, service)

	awaitDelivered(t, delivered)

	require.True(t, hasLogRecord(logs.String(), "level=WARN", "user_id="+studentID),
		"expected Warn record with user_id")
	// Запись Error делает обработчик ошибок в своей горутине — даём ему время.
	require.Never(t, func() bool {
		return hasLogRecord(logs.String(), "level=ERROR")
	}, 100*time.Millisecond, 10*time.Millisecond, "expected no Error record")
}

// Охрана условия D5: терминальный исход не поглощает отказ auth.
func TestReportingService_DeliverySessionResult_AuthFailure(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	service, authClient, delivered := newDeliveryTestService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).
		Return(nil, errors.Wrap(entities.ErrInternal, authFailureMessage))

	deliverSessions(t, service)

	awaitDelivered(t, delivered)

	// Задача вернула ошибку, и она ушла в канал ошибок: её записал обработчик ошибок
	// (в своей горутине). Прямая запись в задаче содержит тот же текст, поэтому
	// ищем запись с сообщением обработчика.
	require.Eventually(t, func() bool {
		return hasLogRecord(logs.String(), "level=ERROR", `msg="error message"`, authFailureMessage)
	}, 5*time.Second, 10*time.Millisecond, "expected the failed task error to reach the error handler")
}

func TestReportingService_WorkerSurvivesTaskPanic(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	service, authClient, delivered := newDeliveryTestService(t)

	const panicValue = "task panicked: boom"
	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).DoAndReturn(
		func(context.Context, string) (*entities.LinkedMentorAndStudent, error) {
			panic(panicValue)
		})

	deliverSessions(t, service)

	awaitDelivered(t, delivered)

	require.Eventually(t, func() bool {
		return hasLogRecord(logs.String(), "level=ERROR", panicValue)
	}, 5*time.Second, 10*time.Millisecond, "expected Error record with the panic value")
}
