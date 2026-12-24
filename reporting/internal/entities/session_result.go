package entities

import (
	"fmt"
	"strings"

	"github.com/pkg/errors"
)

const (
	SessionResultType = "session_result"
)

// SessionStatus — статус, посчитанный question; reporting показывает его как есть.
type SessionStatus string

const (
	SessionStatusPassed  SessionStatus = "passed"
	SessionStatusFailed  SessionStatus = "failed"
	SessionStatusExpired SessionStatus = "expired"
)

// Question — вопрос сессии: ключируется question_id, не текстом.
type Question struct {
	QuestionID string
	Subject    string
}

// Answer — отправленный пользователем ответ; части вопросов может не быть.
type Answer struct {
	QuestionID string
	Selections []string
}

type SessionResult struct {
	kind       MessageType
	UserID     string
	UserName   string
	GroupTitle string
	Topics     []string
	Questions  []Question
	Answers    []Answer
	Status     SessionStatus
	Score      float64
}

func NewSessionResult(
	userID string,
	userName string,
	groupTitle string,
	topics []string,
	questions []Question,
	answers []Answer,
	status SessionStatus,
	score float64,
) (*SessionResult, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, errors.Wrap(ErrInvalidParam, "user id is empty")
	}

	if strings.TrimSpace(userName) == "" {
		return nil, errors.Wrap(ErrInvalidParam, "user name id is empty")
	}

	if strings.TrimSpace(groupTitle) == "" {
		return nil, errors.Wrap(ErrInvalidParam, "group title id is empty")
	}

	if len(topics) == 0 {
		return nil, errors.Wrap(ErrInvalidParam, "topics list is empty")
	}

	if len(questions) == 0 {
		return nil, errors.Wrap(ErrInvalidParam, "questions list is empty")
	}

	for _, question := range questions {
		if strings.TrimSpace(question.QuestionID) == "" {
			return nil, errors.Wrap(ErrInvalidParam, "question id is empty")
		}
	}

	for _, answer := range answers {
		if strings.TrimSpace(answer.QuestionID) == "" {
			return nil, errors.Wrap(ErrInvalidParam, "answer question id is empty")
		}
	}

	switch status {
	case SessionStatusPassed, SessionStatusFailed, SessionStatusExpired:
	default:
		return nil, errors.Wrap(ErrInvalidParam, "status is outside the enumeration")
	}

	return &SessionResult{
		UserID:     strings.TrimSpace(userID),
		UserName:   userName,
		GroupTitle: groupTitle,
		Topics:     topics,
		Questions:  questions,
		Answers:    answers,
		Status:     status,
		Score:      score,
	}, nil
}

func (sr *SessionResult) GetReport() interface{} {
	return sr
}

func (sr *SessionResult) Kind() MessageType {
	if sr.kind == MessageType("") {
		return NotificationAboutFinishedSession
	}

	return sr.kind
}

func (sr *SessionResult) SetMessageType() {
	sr.kind = MessageType(fmt.Sprintf("%s.%s", ReportType, SessionResultType))
}
