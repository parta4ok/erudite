package entities_test

import (
	"testing"

	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/stretchr/testify/require"
)

func TestNewSessionResult_Valid(t *testing.T) {
	t.Parallel()

	session, err := entities.NewSessionResult(
		"student-1",
		"Ivanov Ivan",
		"Group 1",
		[]string{"topic1", "topic2"},
		[]entities.Question{
			{QuestionID: "2", Subject: "2+2?"},
			{QuestionID: "10", Subject: "3+3?"},
		},
		[]entities.Answer{{QuestionID: "2", Selections: []string{"4"}}},
		entities.SessionStatusPassed,
		75,
	)
	require.NoError(t, err)

	require.Equal(t, "student-1", session.UserID)
	require.Equal(t, []string{"topic1", "topic2"}, session.Topics)
	require.Equal(t, []entities.Question{
		{QuestionID: "2", Subject: "2+2?"},
		{QuestionID: "10", Subject: "3+3?"},
	}, session.Questions)
	require.Equal(t, []entities.Answer{{QuestionID: "2", Selections: []string{"4"}}}, session.Answers)
	require.Equal(t, entities.SessionStatusPassed, session.Status)
	require.Equal(t, float64(75), session.Score)
}

// EC «Сессия без единого ответа»: пустой Answers допустим.
func TestNewSessionResult_EmptyAnswersAllowed(t *testing.T) {
	t.Parallel()

	session, err := entities.NewSessionResult(
		"student-1",
		"Ivanov Ivan",
		"Group 1",
		[]string{"topic1"},
		[]entities.Question{{QuestionID: "2", Subject: "2+2?"}},
		nil,
		entities.SessionStatusFailed,
		0,
	)
	require.NoError(t, err)
	require.Empty(t, session.Answers)
}

func TestNewSessionResult_EmptyQuestionsRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewSessionResult(
		"student-1",
		"Ivanov Ivan",
		"Group 1",
		[]string{"topic1"},
		nil,
		nil,
		entities.SessionStatusPassed,
		75,
	)
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewSessionResult_InvalidStatusRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewSessionResult(
		"student-1",
		"Ivanov Ivan",
		"Group 1",
		[]string{"topic1"},
		[]entities.Question{{QuestionID: "2", Subject: "2+2?"}},
		nil,
		entities.SessionStatus("unknown"),
		75,
	)
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewSessionResult_EmptyIDsRejected(t *testing.T) {
	t.Parallel()

	base := func(questions []entities.Question, answers []entities.Answer) (
		*entities.SessionResult, error,
	) {
		return entities.NewSessionResult(
			"student-1", "Ivanov Ivan", "Group 1", []string{"topic1"},
			questions, answers, entities.SessionStatusPassed, 75,
		)
	}

	_, err := base([]entities.Question{{QuestionID: "", Subject: "2+2?"}}, nil)
	require.ErrorIs(t, err, entities.ErrInvalidParam)

	_, err = base(
		[]entities.Question{{QuestionID: "2", Subject: "2+2?"}},
		[]entities.Answer{{QuestionID: "", Selections: []string{"4"}}},
	)
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

// EC «Событие готовности отчёта»: SetMessageType ставит report.session_result без ФИО.
func TestSessionResult_SetMessageType(t *testing.T) {
	t.Parallel()

	session, err := entities.NewSessionResult(
		"student-1",
		"Ivanov Ivan",
		"Group 1",
		[]string{"topic1"},
		[]entities.Question{{QuestionID: "2", Subject: "2+2?"}},
		[]entities.Answer{{QuestionID: "2", Selections: []string{"4"}}},
		entities.SessionStatusPassed,
		75,
	)
	require.NoError(t, err)

	session.SetMessageType()

	require.Equal(t, entities.MessageType("report.session_result"), session.Kind())
}
