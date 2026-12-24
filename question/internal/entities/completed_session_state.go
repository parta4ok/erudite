package entities

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
)

var (
	_ SessionState = (*CompletedSessionState)(nil)
)

const (
	DefaultBorderResult = 60.0
)

type CompletedSessionState struct {
	questions map[string]Question
	answers   []*UserAnswer
	holder    StateHolder
	startedAt time.Time
	isExpired bool
}

func NewCompletedSessionState(
	questions map[string]Question,
	holder StateHolder,
	answers []*UserAnswer,
	startedAt time.Time,
	isExpired bool,
) *CompletedSessionState {
	return &CompletedSessionState{
		questions: questions,
		holder:    holder,
		answers:   answers,
		startedAt: startedAt,
		isExpired: isExpired,
	}
}

func (state *CompletedSessionState) GetStatus() string {
	return CompletedState
}

func (state *CompletedSessionState) SetQuestions(_ map[string]Question,
	duration time.Duration) error {
	return errors.Wrapf(ErrInvalidState, "%s not support `SetQuestions`", state.GetStatus())
}

func (state *CompletedSessionState) SetUserAnswer(_ []*UserAnswer) error {
	return errors.Wrapf(ErrInvalidState, "%s not support `SetUserAnswer`", state.GetStatus())
}

func (state *CompletedSessionState) GetSessionResult() (*SessionResult, error) {
	result := &SessionResult{
		Questions: make([]ResultQuestion, 0, len(state.questions)),
	}
	for _, question := range state.questions {
		result.Questions = append(result.Questions, ResultQuestion{
			QuestionID: question.ID(),
			Subject:    question.Subject(),
		})
	}
	slices.SortFunc(result.Questions, func(a, b ResultQuestion) int {
		return compareQuestionIDs(a.QuestionID, b.QuestionID)
	})

	if state.isExpired {
		result.Status = StatusExpired
		result.Answers = state.expiredAnswers()
		return result, nil
	}

	var countOfCorrectUserAnswers int
	answers := make([]ResultAnswer, 0, len(state.answers))
	for _, userAnswer := range state.answers {
		question, ok := state.questions[userAnswer.questionID]
		if !ok {
			return nil, errors.Wrapf(ErrInvalidParam,
				"user answer has invalid question id: %s", userAnswer.questionID)
		}
		if state.isAnswerCorrect(question, userAnswer) {
			countOfCorrectUserAnswers++
		}
		answers = append(answers, ResultAnswer{
			QuestionID: userAnswer.questionID,
			Selections: userAnswer.answer,
		})
	}
	slices.SortFunc(answers, func(a, b ResultAnswer) int {
		return compareQuestionIDs(a.QuestionID, b.QuestionID)
	})

	result.Answers = answers
	result.Score = float64(countOfCorrectUserAnswers) / float64(len(state.questions)) * 100
	if result.Score >= DefaultBorderResult {
		result.Status = StatusPassed
	} else {
		result.Status = StatusFailed
	}

	return result, nil
}

// Результат истёкшей сессии не проверяет ответы: ответ на вопрос вне сессии
// пропускается, в событие не попадает.
func (state *CompletedSessionState) expiredAnswers() []ResultAnswer {
	answers := make([]ResultAnswer, 0, len(state.answers))
	for _, userAnswer := range state.answers {
		if _, ok := state.questions[userAnswer.questionID]; !ok {
			continue
		}
		answers = append(answers, ResultAnswer{
			QuestionID: userAnswer.questionID,
			Selections: userAnswer.answer,
		})
	}
	slices.SortFunc(answers, func(a, b ResultAnswer) int {
		return compareQuestionIDs(a.QuestionID, b.QuestionID)
	})
	return answers
}

// Порядок списка события — по возрастанию числового question_id; нечисловой id считается
// нулём (в БД идентификаторы BIGINT, нечисловые встречаются только в тестах). Численно
// равные id сравниваются как строки: вопросы приходят из map, порядок иначе не задан.
func compareQuestionIDs(a, b string) int {
	na, _ := strconv.ParseInt(a, 10, 64)
	nb, _ := strconv.ParseInt(b, 10, 64)
	if na != nb {
		return cmp.Compare(na, nb)
	}
	return strings.Compare(a, b)
}

func (state *CompletedSessionState) isAnswerCorrect(question Question, answer *UserAnswer) bool {
	return question.IsAnswerCorrect(answer)
}

func (state *CompletedSessionState) GetSessionDurationLimit() (time.Duration, error) {
	return time.Duration(0), errors.Wrapf(
		ErrInvalidState, "%s not support `GetSessionDurationLimit`", state.GetStatus())
}

func (state *CompletedSessionState) IsExpired() (bool, error) {
	return state.isExpired, nil
}

func (state *CompletedSessionState) GetQuestions() ([]Question, error) {
	questionsList := make([]Question, 0, len(state.questions))
	for _, question := range state.questions {
		questionsList = append(questionsList, question)
	}

	return questionsList, nil
}

func (state *CompletedSessionState) GetStartedAt() (time.Time, error) {
	return state.startedAt, nil
}

func (state *CompletedSessionState) GetUserAnswers() ([]*UserAnswer, error) {
	return state.answers, nil
}

func (state *CompletedSessionState) IsDailySessionLimitReached(_ context.Context, _ string,
	_ []string, _ int) (bool, error) {
	return false, errors.Wrapf(
		ErrInvalidState, "%s not support `IsDailySessionLimitReached`", state.GetStatus())
}
