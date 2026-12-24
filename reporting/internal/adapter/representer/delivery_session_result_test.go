package representer_test

import (
	"context"
	"testing"
	"time"

	"github.com/parta4ok/kvs/reporting/internal/adapter/representer"
	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/cases/testdata"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// EC «Отчёт по сессии строится по спискам события»: отчёты по сессии без единого
// ответа и по истёкшей сессии формируются — публикуется одно событие готовности
// отчёта с kind = report.session_result. Репрезентер настоящий: путь целиком,
// как в eventProcessing.
func TestProcessSessionResult_PublishesReportEvent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []entities.Answer
		status  entities.SessionStatus
		score   float64
	}{
		{name: "no answers", answers: nil, status: entities.SessionStatusPassed, score: 75},
		{name: "expired", answers: nil, status: entities.SessionStatusExpired, score: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			t.Cleanup(ctrl.Finish)

			broker := testdata.NewMockMessageBroker(ctrl)
			authClient := testdata.NewMockAuthClient(ctrl)
			questionClient := testdata.NewMockQuestionClient(ctrl)

			authClient.EXPECT().GetLinkedUsers(gomock.Any(), "student-1").Return(
				&entities.LinkedMentorAndStudent{
					Mentor: &entities.User{
						ID: "mentor-1", Fullname: "Mentor", Contacts: map[string]string{"email": "m@kvs.ru"},
					},
					Student: &entities.User{
						ID: "student-1", Fullname: "Ivanov Ivan", GroupID: "group-1",
					},
				}, nil)
			authClient.EXPECT().GetGroupTitleByID(gomock.Any(), "group-1").Return("Group 1", nil)

			delivered := make(chan struct{}, 1)
			broker.EXPECT().ReportEvent(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, event entities.Event) error {
					require.Equal(t, entities.MessageType("report.session_result"), event.Kind())
					require.Equal(t, entities.Format("html"), event.Format())
					require.NotEmpty(t, event.Payload())
					delivered <- struct{}{}
					return nil
				})

			rep, err := representer.NewRepresenter()
			require.NoError(t, err)

			service, err := cases.NewReportingService(
				broker, rep, "html", authClient, questionClient, 1, 10, 3*time.Second)
			require.NoError(t, err)
			t.Cleanup(func() { _ = service.Stop() })

			session, err := entities.NewSessionResult(
				"student-1", "Ivanov Ivan", "Group 1", []string{"topic1"},
				[]entities.Question{{QuestionID: "2", Subject: "2+2?"}},
				tc.answers, tc.status, tc.score,
			)
			require.NoError(t, err)

			require.NoError(t, service.ProcessSessionResult(context.Background(), session, ""))

			select {
			case <-delivered:
			case <-time.After(5 * time.Second):
				require.Fail(t, "report ready event was not published")
			}
		})
	}
}
