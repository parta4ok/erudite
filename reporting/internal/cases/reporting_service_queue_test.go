package cases_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/cases/testdata"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	entitiesTestdata "github.com/parta4ok/kvs/reporting/internal/entities/testdata"
)

// RHA «Отчёты ментора по субъекту токена»: «Очередь переполнена» — при заполненной
// очереди GetPassedTopicsByGroups немедленно возвращает ErrServiceUnavailable,
// запрос не ставится в очередь; принятые ранее задачи выполняются.
func TestReportingService_GetPassedTopicsByGroups_QueueOverflow(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	broker := testdata.NewMockMessageBroker(ctrl)
	authClient := testdata.NewMockAuthClient(ctrl)
	questionClient := testdata.NewMockQuestionClient(ctrl)
	representer := entitiesTestdata.NewMockRepresenter(ctrl)

	var once sync.Once
	started := make(chan struct{})
	release := make(chan struct{})

	students := []entities.Student{
		{
			ID:       "student1",
			Name:     "Test Student 1",
			FullName: "Test Student One",
			Group:    entities.Group{ID: "group1", Title: "Group 1"},
		},
	}

	// Сигнал started — воркер взял первую задачу и вошёл в GetMentorGroups:
	// без него вторая задача могла попасть в занятый буфер — мнимый отказ.
	authClient.EXPECT().GetMentorGroups(gomock.Any(), "mentor-1").DoAndReturn(
		func(context.Context, string) ([]entities.Student, error) {
			once.Do(func() { close(started) })
			<-release
			return students, nil
		}).Times(2)

	passedTopics := map[string][]entities.Topic{
		"student1": {{ID: "topic1", Title: "Topic 1"}},
	}
	questionClient.EXPECT().GetPassedStudentsTopics(gomock.Any(), gomock.Any()).
		Return(passedTopics, nil).Times(2)

	authClient.EXPECT().GetUserByID(gomock.Any(), "mentor-1").
		Return(&entities.User{ID: "mentor-1", Name: "Test Mentor"}, nil).Times(2)

	representer.EXPECT().ConvertToFormat(gomock.Any(), gomock.Any()).
		Return([]byte("report"), nil).Times(2)

	delivered := make(chan struct{}, 2)
	broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, entities.Event) error {
			delivered <- struct{}{}
			return nil
		}).Times(2)

	service, err := cases.NewReportingService(
		broker, representer, "json", authClient, questionClient, 1, 1, time.Second*3,
	)
	require.NoError(t, err)
	t.Cleanup(func() { service.Stop() })

	ctx := context.Background()

	// Вызов 1 занимает воркер и буфер; после сигнала started буфер свободен.
	require.NoError(t, service.GetPassedTopicsByGroups(ctx, "mentor-1"))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		require.Fail(t, "worker did not take the first task")
	}

	// Вызов 2 занимает освободившийся буфер.
	require.NoError(t, service.GetPassedTopicsByGroups(ctx, "mentor-1"))

	// Вызов 3: очередь заполнена — немедленный отказ, запрос не ставится в очередь.
	third := make(chan error, 1)
	go func() {
		third <- service.GetPassedTopicsByGroups(ctx, "mentor-1")
	}()
	select {
	case err := <-third:
		require.ErrorIs(t, err, entities.ErrServiceUnavailable)
	case <-time.After(5 * time.Second):
		close(release)
		require.Fail(t, "queue full: expected immediate ErrServiceUnavailable, call blocked")
	}

	// Разблокировка: принятые ранее задачи выполняются — отправлены два отчёта.
	close(release)
	for range 2 {
		select {
		case <-delivered:
		case <-time.After(5 * time.Second):
			require.Fail(t, "accepted task did not reach ReportEvent after release")
		}
	}
}
