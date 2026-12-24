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
	// studentID — студент события, которое проверяется тестом.
	studentID = "student-id"
	// nextStudentID — маркер: отчёт этого студента подтверждает, что обработка продолжилась.
	nextStudentID = "next-student-id"

	authFailureMessage   = "get linked users failure"
	groupNotFoundMessage = "group not found"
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

// hasLogRecord сообщает, есть ли в логе запись, содержащую все подстроки wants.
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

// newSessionService возвращает сервис с одним воркером и моками зависимостей;
// ожидания задаёт тест.
func newSessionService(t *testing.T) (
	*cases.ReportingService,
	*testdata.MockAuthClient,
	*testdata.MockMessageBroker,
	*entitiesTestdata.MockRepresenter,
) {
	t.Helper()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	broker := testdata.NewMockMessageBroker(ctrl)
	authClient := testdata.NewMockAuthClient(ctrl)
	questionClient := testdata.NewMockQuestionClient(ctrl)
	representer := entitiesTestdata.NewMockRepresenter(ctrl)

	service, err := cases.NewReportingService(
		broker, representer, "json", authClient, questionClient, 1, 10, time.Second*3,
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = service.Stop() })

	return service, authClient, broker, representer
}

func linkedStudent(userID string) *entities.LinkedMentorAndStudent {
	return &entities.LinkedMentorAndStudent{
		Mentor:  &entities.User{ID: "mentor-id", Name: "mentor@kvs.ru", Fullname: "Mentor"},
		Student: &entities.User{ID: userID, Fullname: "Student", GroupID: "group-id"},
	}
}

// expectSessionPipeline настраивает моки до публикации отчёта по сессии студента userID.
func expectSessionPipeline(
	authClient *testdata.MockAuthClient,
	representer *entitiesTestdata.MockRepresenter,
	userID string,
) {
	authClient.EXPECT().GetLinkedUsers(gomock.Any(), userID).Return(linkedStudent(userID), nil)
	authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-id").Return("Group 1", nil)
	representer.EXPECT().ConvertToFormat(gomock.Any(), gomock.Any()).Return([]byte("report"), nil)
}

func awaitDelivered(t *testing.T, delivered <-chan struct{}) {
	t.Helper()

	select {
	case <-delivered:
	case <-time.After(5 * time.Second):
		require.Fail(t, "report did not reach ReportEvent")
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

// RD «Подтверждение после обработки»: «Auth недоступен при первой доставке» и
// «Reporting запущен раньше auth» — сбой вызова auth возвращается вызывающему
// как временная ошибка; цепочка sentinel-ошибки и причина сохраняются
// (требование «Ошибка адаптера хранит sentinel-ошибку и причину»).
func TestReportingService_ProcessSessionResult_AuthFailure(t *testing.T) {
	service, authClient, _, _ := newSessionService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).
		Return(nil, errors.Wrap(entities.ErrInternal, authFailureMessage))

	err := service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), "")

	require.ErrorIs(t, err, entities.ErrInternal)
	require.Contains(t, err.Error(), authFailureMessage)
	require.False(t, entities.IsFinal(err))
}

// RD «Подтверждение после обработки»: «Публикация отчёта не удалась» —
// ошибка брокера возвращается вызывающему как временная.
func TestReportingService_ProcessSessionResult_BrokerFailure(t *testing.T) {
	service, authClient, broker, representer := newSessionService(t)

	expectSessionPipeline(authClient, representer, studentID)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).
		Return(errors.Wrap(entities.ErrInternal, "report event failure"))

	err := service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), "")

	require.ErrorIs(t, err, entities.ErrInternal)
	require.False(t, entities.IsFinal(err))
}

// RD «Окончательные исходы события»: «Группа не найдена» — ErrNotFound,
// исход окончательный.
func TestReportingService_ProcessSessionResult_GroupNotFound(t *testing.T) {
	service, authClient, _, _ := newSessionService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).
		Return(linkedStudent(studentID), nil)
	authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-id").
		Return("", errors.Wrap(entities.ErrNotFound, groupNotFoundMessage))

	err := service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), "")

	require.ErrorIs(t, err, entities.ErrNotFound)
	require.Contains(t, err.Error(), groupNotFoundMessage)
	require.True(t, entities.IsFinal(err))
}

// RD «Окончательные исходы события»: «Событие невалидно по домену» —
// событие без тем отвергается конструктором домена, исход окончательный.
func TestReportingService_ProcessSessionResult_EventInvalidByDomain(t *testing.T) {
	service, authClient, _, _ := newSessionService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).
		Return(linkedStudent(studentID), nil)
	authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-id").Return("Group 1", nil)

	session := &entities.SessionResult{
		UserID:     studentID,
		UserName:   "Student Name",
		GroupTitle: "Group 1",
		Questions:  []entities.Question{{QuestionID: "1", Subject: "question1"}},
		Answers:    []entities.Answer{{QuestionID: "1", Selections: []string{"answer1"}}},
		Status:     entities.SessionStatusPassed,
		Score:      85,
	}

	err := service.ProcessSessionResult(context.Background(), session, "")

	require.ErrorIs(t, err, entities.ErrInvalidParam)
	require.True(t, entities.IsFinal(err))
}

// RD «Окончательные исходы события»: «Иная ошибка — временная» —
// неперечисленная ошибка не классифицируется как окончательная.
func TestReportingService_ProcessSessionResult_OtherErrorIsTemporary(t *testing.T) {
	service, authClient, _, _ := newSessionService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).
		Return(nil, errors.New("unexpected dependency failure"))

	err := service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), "")

	require.Error(t, err)
	require.False(t, entities.IsFinal(err))
}

// RD «Изоляция воркеров от паники»: «Паника при обработке события» — паника
// превращается в ошибку, следующий вызов работает.
func TestReportingService_ProcessSessionResult_Panic(t *testing.T) {
	service, authClient, broker, representer := newSessionService(t)

	const panicValue = "session processing panicked: boom"
	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).DoAndReturn(
		func(context.Context, string) (*entities.LinkedMentorAndStudent, error) {
			panic(panicValue)
		})

	err := service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), "")

	require.ErrorIs(t, err, entities.ErrInternal)
	require.Contains(t, err.Error(), panicValue)
	require.False(t, entities.IsFinal(err))

	expectSessionPipeline(authClient, representer, nextStudentID)
	delivered := make(chan struct{}, 1)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, entities.Event) error {
			delivered <- struct{}{}
			return nil
		})

	require.NoError(t, service.ProcessSessionResult(
		context.Background(), newSessionResult(t, nextStudentID), ""))
	awaitDelivered(t, delivered)
}

// Действующее требование «Результат сессии без получателя»: ErrNotFound от
// GetLinkedUsers — штатный исход, предупреждение с user_id, отчёта нет.
func TestReportingService_ProcessSessionResult_StudentWithoutMentor(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	service, authClient, _, _ := newSessionService(t)

	authClient.EXPECT().GetLinkedUsers(gomock.Any(), studentID).Return(nil, entities.ErrNotFound)

	require.NoError(t, service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), ""))

	require.True(t, hasLogRecord(logs.String(), "level=WARN", "user_id="+studentID),
		"expected Warn record with user_id")
	require.False(t, hasLogRecord(logs.String(), "level=ERROR"),
		"no-recipient outcome must not be logged as error")
}

// RD «Один отчёт на сообщение» (звено cases): ключ события доходит до
// публикации; пустой ключ — событие уходит без ключа.
func TestReportingService_ProcessSessionResult_DedupIDReachesPublisher(t *testing.T) {
	service, authClient, broker, representer := newSessionService(t)

	keys := make(chan string, 2)
	captureKey := func(_ context.Context, event entities.Event) error {
		keys <- event.DedupID()
		return nil
	}

	const reportID = "42-1735027200"
	expectSessionPipeline(authClient, representer, studentID)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(captureKey)

	require.NoError(t, service.ProcessSessionResult(
		context.Background(), newSessionResult(t, studentID), reportID))

	expectSessionPipeline(authClient, representer, nextStudentID)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(captureKey)

	require.NoError(t, service.ProcessSessionResult(
		context.Background(), newSessionResult(t, nextStudentID), ""))

	require.Equal(t, reportID, <-keys)
	require.Empty(t, <-keys)
}

// RD «Изоляция воркеров от паники»: «Задача паникует» (действующий) — паника
// задачи HTTP-пути логируется как ошибка, воркер продолжает выбирать задачи.
func TestReportingService_WorkerSurvivesTaskPanic(t *testing.T) {
	// Без t.Parallel(): тест подменяет slog.Default.
	logs := captureLogs(t)

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	broker := testdata.NewMockMessageBroker(ctrl)
	authClient := testdata.NewMockAuthClient(ctrl)
	questionClient := testdata.NewMockQuestionClient(ctrl)
	representer := entitiesTestdata.NewMockRepresenter(ctrl)

	const panicValue = "task panicked: boom"
	authClient.EXPECT().GetMentorGroups(gomock.Any(), "mentor-1").DoAndReturn(
		func(context.Context, string) ([]entities.Student, error) {
			panic(panicValue)
		})

	students := []entities.Student{
		{ID: "student-1", FullName: "Student", Group: entities.Group{ID: "group-1", Title: "Group 1"}},
	}
	authClient.EXPECT().GetMentorGroups(gomock.Any(), "mentor-2").Return(students, nil)
	questionClient.EXPECT().GetPassedStudentsTopics(gomock.Any(), gomock.Any()).
		Return(map[string][]entities.Topic{}, nil)
	authClient.EXPECT().GetUserByID(gomock.Any(), "mentor-2").
		Return(&entities.User{ID: "mentor-2", Fullname: "Mentor"}, nil)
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
	t.Cleanup(func() { _ = service.Stop() })

	ctx := context.Background()
	require.NoError(t, service.GetPassedTopicsByGroups(ctx, "mentor-1"))
	require.NoError(t, service.GetPassedTopicsByGroups(ctx, "mentor-2"))

	awaitDelivered(t, delivered)

	require.Eventually(t, func() bool {
		return hasLogRecord(logs.String(), "level=ERROR", panicValue)
	}, 5*time.Second, 10*time.Millisecond, "expected Error record with the panic value")
}
