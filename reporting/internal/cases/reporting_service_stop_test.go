package cases_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/cases/testdata"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	entitiesTestdata "github.com/parta4ok/kvs/reporting/internal/entities/testdata"
)

// RD «Отчёт по пройденным темам дорабатывается при остановке»: «Запрос получен
// перед остановкой» (звено cases); study_platform-50a.6 — задачи HTTP-пути,
// принятые до Stop(), выполняются до конца: остановка при занятом воркере
// и непустой очереди не теряет поставленные задачи.
func TestReportingService_StopDrainsAcceptedTasks(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	broker := testdata.NewMockMessageBroker(ctrl)
	authClient := testdata.NewMockAuthClient(ctrl)
	questionClient := testdata.NewMockQuestionClient(ctrl)
	representer := entitiesTestdata.NewMockRepresenter(ctrl)

	const total = 12

	release := make(chan struct{})

	students := []entities.Student{
		{ID: "student-1", FullName: "Student", Group: entities.Group{ID: "group-1", Title: "Group 1"}},
	}
	authClient.EXPECT().GetMentorGroups(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, string) ([]entities.Student, error) {
			<-release
			return students, nil
		}).Times(total)
	questionClient.EXPECT().GetPassedStudentsTopics(gomock.Any(), gomock.Any()).
		Return(map[string][]entities.Topic{}, nil).Times(total)
	authClient.EXPECT().GetUserByID(gomock.Any(), gomock.Any()).
		Return(&entities.User{ID: "mentor-1", Fullname: "Mentor"}, nil).Times(total)
	representer.EXPECT().ConvertToFormat(gomock.Any(), gomock.Any()).
		Return([]byte("report"), nil).Times(total)

	executed := make(chan struct{}, total)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, entities.Event) error {
			executed <- struct{}{}
			return nil
		}).Times(total)

	// Один воркер: первая задача занимает его и блокируется, остальные копятся в очереди.
	service, err := cases.NewReportingService(
		broker, representer, "json", authClient, questionClient, 1, total, time.Second*3,
	)
	require.NoError(t, err)

	ctx := context.Background()
	for range total {
		require.NoError(t, service.GetPassedTopicsByGroups(ctx, "mentor-1"))
	}

	// Stop при занятом воркере и непустой очереди.
	stopped := make(chan error, 1)
	go func() { stopped <- service.Stop() }()

	close(release)

	// Все принятые задачи выполнены, ни одна не потеряна.
	for range total {
		select {
		case <-executed:
		case <-time.After(5 * time.Second):
			require.Fail(t, "accepted task lost at shutdown: queue was not drained")
		}
	}

	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		require.Fail(t, "Stop did not return after queue drain")
	}
}

// Новые задачи HTTP-пути после остановки отклоняются: ErrReportingServiceStopped,
// ни один вызов зависимостей не происходит (моки без ожиданий).
func TestReportingService_RejectsNewTasksAfterStop(t *testing.T) {
	t.Parallel()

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

	require.NoError(t, service.Stop())

	err = service.GetPassedTopicsByGroups(context.Background(), "mentor-1")
	require.ErrorIs(t, err, entities.ErrReportingServiceStopped)
}
