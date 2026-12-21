package postgres_test

import (
	"testing"

	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/stretchr/testify/require"
)

// QuestionFactory allows at most 4 variants, so there are at most 15 non-empty variant subsets.
func findCorrectAnswer(q entities.Question) ([]string, bool) {
	for mask := 1; mask < 1<<len(q.Variants()); mask++ {
		answer := subset(q.Variants(), mask)
		if isAnswerCorrect(q, answer) {
			return answer, true
		}
	}

	return nil, false
}

func findWrongAnswer(q entities.Question) ([]string, bool) {
	for _, variant := range q.Variants() {
		answer := []string{variant}
		if !isAnswerCorrect(q, answer) {
			return answer, true
		}
	}

	return nil, false
}

func isAnswerCorrect(q entities.Question, answer []string) bool {
	userAnswer, err := entities.NewUserAnswer(q.ID(), answer)
	if err != nil {
		return false
	}

	return q.IsAnswerCorrect(userAnswer)
}

func subset(variants []string, mask int) []string {
	answer := make([]string, 0, len(variants))

	for i, variant := range variants {
		if mask&(1<<i) != 0 {
			answer = append(answer, variant)
		}
	}

	return answer
}

func TestFindAnswers(t *testing.T) {
	tests := []struct {
		name         string
		question     entities.Question
		correctFound bool
		wrongFound   bool
	}{
		{
			name:         "single selection, first variant is correct",
			question:     newTestQuestion(t, entities.SingleSelection, []string{"a", "b", "c", "d"}, []string{"a"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "single selection, last variant is correct",
			question:     newTestQuestion(t, entities.SingleSelection, []string{"a", "b", "c", "d"}, []string{"d"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "multi selection with 2 correct",
			question:     newTestQuestion(t, entities.MultiSelection, []string{"a", "b", "c", "d"}, []string{"b", "d"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "multi selection with 3 correct",
			question:     newTestQuestion(t, entities.MultiSelection, []string{"a", "b", "c", "d"}, []string{"a", "c", "d"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "multi selection with 4 correct",
			question:     newTestQuestion(t, entities.MultiSelection, []string{"a", "b", "c", "d"}, []string{"a", "b", "c", "d"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "true or false, true",
			question:     newTestQuestion(t, entities.TrueOrFalse, nil, []string{"true"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:         "true or false, false",
			question:     newTestQuestion(t, entities.TrueOrFalse, nil, []string{"false"}),
			correctFound: true,
			wrongFound:   true,
		},
		{
			name:       "correct answer is not among variants",
			question:   newTestQuestion(t, entities.SingleSelection, []string{"a", "b", "c", "d"}, []string{"x"}),
			wrongFound: true,
		},
		{
			name:         "the only variant is correct",
			question:     newTestQuestion(t, entities.SingleSelection, []string{"a"}, []string{"a"}),
			correctFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			correct, found := findCorrectAnswer(tt.question)
			require.Equal(t, tt.correctFound, found, "correct answer")

			wrong, found := findWrongAnswer(tt.question)
			require.Equal(t, tt.wrongFound, found, "wrong answer")

			if tt.correctFound {
				require.True(t, isRatedCorrect(t, tt.question, correct))
			}
			if tt.wrongFound {
				require.False(t, isRatedCorrect(t, tt.question, wrong))
			}
		})
	}
}

func isRatedCorrect(t *testing.T, q entities.Question, answer []string) bool {
	t.Helper()

	userAnswer, err := entities.NewUserAnswer(q.ID(), answer)
	require.NoError(t, err)

	return q.IsAnswerCorrect(userAnswer)
}

func newTestQuestion(t *testing.T, questionType entities.QuestionType, variants,
	correct []string) entities.Question {
	t.Helper()

	question, err := (&entities.QuestionFactory{}).NewQuestion("1", questionType, "topic", "subject",
		variants, correct)
	require.NoError(t, err)

	return question
}
