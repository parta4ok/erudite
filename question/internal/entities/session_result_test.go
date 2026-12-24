package entities_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/parta4ok/kvs/question/internal/entities"
)

func newSingleQuestion(t *testing.T, id, subject string) entities.Question {
	t.Helper()

	question, err := (&entities.QuestionFactory{}).NewQuestion(id, entities.SingleSelection,
		"go-basics", subject, []string{"variant-1", "variant-2"}, []string{"variant-1"})
	require.NoError(t, err)

	return question
}

func newUserAnswer(t *testing.T, questionID, selection string) *entities.UserAnswer {
	t.Helper()

	answer, err := entities.NewUserAnswer(questionID, []string{selection})
	require.NoError(t, err)

	return answer
}

func questionIDs(questions []entities.ResultQuestion) []string {
	ids := make([]string, 0, len(questions))
	for _, question := range questions {
		ids = append(ids, question.QuestionID)
	}
	return ids
}

func answerIDs(answers []entities.ResultAnswer) []string {
	ids := make([]string, 0, len(answers))
	for _, answer := range answers {
		ids = append(ids, answer.QuestionID)
	}
	return ids
}

// EC «Событие завершения сессии»: «Одинаковые тексты вопросов» — списки ключируются
// question_id: у двух вопросов один subject, в результате оба со своими ответами.
func TestCompletedSessionState_GetSessionResult_SameSubject(t *testing.T) {
	t.Parallel()

	questions := map[string]entities.Question{
		"1": newSingleQuestion(t, "1", "Одинаковый текст вопроса?"),
		"2": newSingleQuestion(t, "2", "Одинаковый текст вопроса?"),
	}
	answers := []*entities.UserAnswer{
		newUserAnswer(t, "1", "variant-1"),
		newUserAnswer(t, "2", "variant-2"),
	}

	state := entities.NewCompletedSessionState(questions, nil, answers, time.Now(), false)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Len(t, result.Questions, 2)
	require.Equal(t, []string{"1", "2"}, questionIDs(result.Questions))
	require.Equal(t, result.Questions[0].Subject, result.Questions[1].Subject)
	require.Len(t, result.Answers, 2)
	require.Equal(t, []string{"1", "2"}, answerIDs(result.Answers))
	require.Equal(t, []string{"variant-1"}, result.Answers[0].Selections)
	require.Equal(t, []string{"variant-2"}, result.Answers[1].Selections)
}

// EC «Порядок списков события»: «Порядок вопросов» — списки упорядочены по возрастанию
// числового question_id: 37, 2, 10 → 2, 10, 37.
func TestCompletedSessionState_GetSessionResult_QuestionOrder(t *testing.T) {
	t.Parallel()

	questions := map[string]entities.Question{
		"37": newSingleQuestion(t, "37", "37?"),
		"2":  newSingleQuestion(t, "2", "2?"),
		"10": newSingleQuestion(t, "10", "10?"),
	}
	answers := []*entities.UserAnswer{
		newUserAnswer(t, "37", "variant-1"),
		newUserAnswer(t, "10", "variant-1"),
	}

	state := entities.NewCompletedSessionState(questions, nil, answers, time.Now(), false)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Equal(t, []string{"2", "10", "37"}, questionIDs(result.Questions))
	require.Equal(t, []string{"10", "37"}, answerIDs(result.Answers))
}

// Идентификатор, не разбирающийся как число, считается нулём (в БД — BIGINT).
func TestCompletedSessionState_GetSessionResult_NonNumericQuestionID(t *testing.T) {
	t.Parallel()

	questions := map[string]entities.Question{
		"q-ghost": newSingleQuestion(t, "q-ghost", "ghost?"),
		"2":       newSingleQuestion(t, "2", "2?"),
	}

	state := entities.NewCompletedSessionState(questions, nil, nil, time.Now(), false)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Equal(t, []string{"q-ghost", "2"}, questionIDs(result.Questions))
}

// EC «Событие завершения сессии»: «Сессия без единого ответа» — Answers пуст,
// Questions содержит все вопросы сессии.
func TestCompletedSessionState_GetSessionResult_NoAnswers(t *testing.T) {
	t.Parallel()

	questions := map[string]entities.Question{
		"1": newSingleQuestion(t, "1", "1?"),
		"2": newSingleQuestion(t, "2", "2?"),
	}

	state := entities.NewCompletedSessionState(questions, nil, nil, time.Now(), false)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Equal(t, entities.StatusFailed, result.Status)
	require.Zero(t, result.Score)
	require.Equal(t, "0.00 percents", result.GradeText())
	require.Len(t, result.Questions, 2)
	require.Empty(t, result.Answers)
}

// EC «Событие завершения сессии»: «Ответ на вопрос вне сессии» — для истёкшей сессии
// чужой ответ не ошибка: в Answers входят только ответы на вопросы из questions.
func TestCompletedSessionState_GetSessionResult_ExpiredDanglingAnswer(t *testing.T) {
	t.Parallel()

	questions := map[string]entities.Question{
		"1": newSingleQuestion(t, "1", "1?"),
	}
	answers := []*entities.UserAnswer{
		newUserAnswer(t, "1", "variant-1"),
		newUserAnswer(t, "q-ghost", "variant-1"),
	}

	state := entities.NewCompletedSessionState(questions, nil, answers, time.Now(), true)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Equal(t, entities.StatusExpired, result.Status)
	require.Len(t, result.Questions, 1)
	require.Equal(t, []string{"1"}, answerIDs(result.Answers))
}

// Порог сдачи: Status = passed при Score ≥ DefaultBorderResult.
func TestCompletedSessionState_GetSessionResult_BorderScore(t *testing.T) {
	t.Parallel()

	questions := make(map[string]entities.Question, 5)
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		questions[id] = newSingleQuestion(t, id, id+"?")
	}
	answers := []*entities.UserAnswer{
		newUserAnswer(t, "1", "variant-1"),
		newUserAnswer(t, "2", "variant-1"),
		newUserAnswer(t, "3", "variant-1"),
		newUserAnswer(t, "4", "variant-2"),
		newUserAnswer(t, "5", "variant-2"),
	}

	state := entities.NewCompletedSessionState(questions, nil, answers, time.Now(), false)

	result, err := state.GetSessionResult()

	require.NoError(t, err)
	require.Equal(t, entities.StatusPassed, result.Status)
	require.Equal(t, entities.DefaultBorderResult, result.Score)
	require.Equal(t, "60.00 percents", result.GradeText())
}

func TestSessionResult_GradeText(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name   string
		result entities.SessionResult
		want   string
	}{
		{
			name:   "passed",
			result: entities.SessionResult{Status: entities.StatusPassed, Score: 75},
			want:   "75.00 percents",
		},
		{
			name:   "failed",
			result: entities.SessionResult{Status: entities.StatusFailed, Score: 59.99},
			want:   "59.99 percents",
		},
		{
			name:   "expired",
			result: entities.SessionResult{Status: entities.StatusExpired},
			want:   "session expired",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tc.want, tc.result.GradeText())
		})
	}
}
