package representer_test

import (
	"strings"
	"testing"

	"github.com/parta4ok/kvs/reporting/internal/adapter/representer"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/stretchr/testify/require"
)

// convertSessionResult проходит путь cases.eventProcessing: NewSessionResult →
// SetMessageType → ConvertToFormat; без SetMessageType стратегия не выбирается.
func convertSessionResult(
	t *testing.T,
	questions []entities.Question,
	answers []entities.Answer,
	status entities.SessionStatus,
	score float64,
) string {
	t.Helper()

	report, err := entities.NewSessionResult(
		"student-1", "Ivanov Ivan", "Group 1", []string{"topic1"},
		questions, answers, status, score,
	)
	require.NoError(t, err)
	report.SetMessageType()

	rep, err := representer.NewRepresenter()
	require.NoError(t, err)

	html, err := rep.ConvertToFormat(entities.Format("html"), report)
	require.NoError(t, err)

	return string(html)
}

// EC «Отчёт по сессии строится по спискам события»: «Вопрос без ответа».
func TestSessionResultHTML_QuestionWithoutAnswer(t *testing.T) {
	t.Parallel()

	html := convertSessionResult(t,
		[]entities.Question{
			{QuestionID: "2", Subject: "Вопрос про сложение"},
			{QuestionID: "10", Subject: "Вопрос про умножение"},
		},
		nil,
		entities.SessionStatusPassed,
		75,
	)

	require.Contains(t, html, "Вопрос про сложение")
	require.Contains(t, html, "Вопрос про умножение")
	require.Equal(t, 2, strings.Count(html, "Ответ не дан"))
}

// EC «Отчёт по сессии строится по спискам события»: «Отчёт по истёкшей сессии».
func TestSessionResultHTML_ExpiredSession(t *testing.T) {
	t.Parallel()

	html := convertSessionResult(t,
		[]entities.Question{{QuestionID: "2", Subject: "Вопрос про сложение"}},
		nil,
		entities.SessionStatusExpired,
		0,
	)

	require.Contains(t, html, "Время истекло")
	require.Contains(t, html, "session expired")
}

// EC «Событие завершения сессии»: «Одинаковые тексты вопросов» — в отчёте оба
// вопроса, ответ у каждого свой.
func TestSessionResultHTML_SameSubjectQuestions(t *testing.T) {
	t.Parallel()

	const subject = "Одинаковый вопрос"

	html := convertSessionResult(t,
		[]entities.Question{
			{QuestionID: "2", Subject: subject},
			{QuestionID: "10", Subject: subject},
		},
		[]entities.Answer{
			{QuestionID: "2", Selections: []string{"четыре"}},
			{QuestionID: "10", Selections: []string{"пять"}},
		},
		entities.SessionStatusPassed,
		75,
	)

	parts := strings.Split(html, subject)
	require.Len(t, parts, 3, "both questions must be present")

	require.Contains(t, parts[1], "четыре")
	require.NotContains(t, parts[1], "пять")
	require.Contains(t, parts[2], "пять")
	require.NotContains(t, parts[2], "четыре")
}

// EC «Порядок списков события»: отчёт идёт по списку события, порядок сохраняется.
func TestSessionResultHTML_QuestionsInEventOrder(t *testing.T) {
	t.Parallel()

	html := convertSessionResult(t,
		[]entities.Question{
			{QuestionID: "2", Subject: "Question 2"},
			{QuestionID: "10", Subject: "Question 10"},
			{QuestionID: "37", Subject: "Question 37"},
		},
		[]entities.Answer{
			{QuestionID: "2", Selections: []string{"a2"}},
			{QuestionID: "10", Selections: []string{"a10"}},
			{QuestionID: "37", Selections: []string{"a37"}},
		},
		entities.SessionStatusPassed,
		75,
	)

	require.Less(t, strings.Index(html, "Question 2"), strings.Index(html, "Question 10"))
	require.Less(t, strings.Index(html, "Question 10"), strings.Index(html, "Question 37"))
	require.Contains(t, html, "Успех")
	require.Contains(t, html, "75.00 percents")
}

func TestSessionResultHTML_FailedStatus(t *testing.T) {
	t.Parallel()

	html := convertSessionResult(t,
		[]entities.Question{{QuestionID: "2", Subject: "Вопрос про сложение"}},
		[]entities.Answer{{QuestionID: "2", Selections: []string{"4"}}},
		entities.SessionStatusFailed,
		40,
	)

	require.Contains(t, html, "Неудача")
	require.Contains(t, html, "40.00 percents")
	require.NotContains(t, html, "Ответ не дан")
}
