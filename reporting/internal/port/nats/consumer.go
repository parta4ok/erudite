package nats

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	port "github.com/parta4ok/kvs/reporting/internal/port"
	"github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	natsport "github.com/parta4ok/kvs/toolkit/pkg/port/nats"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

type Consumer struct {
	service port.Service
}

func NewConsumer(service port.Service) (*Consumer, error) {
	if service == nil {
		return nil, errors.Wrap(entities.ErrInternal, "service not set")
	}

	return &Consumer{service: service}, nil
}

func (c *Consumer) HandleMessage(msg *nats.Msg) error {
	slog.Info("Received message", slog.String("subject", msg.Subject))

	return c.processEvent(msg)
}

func (c *Consumer) processEvent(msg *nats.Msg) error {
	env, err := eventsv1.Unmarshal(msg.Data)
	if err != nil {
		c.skipContractViolation(msg, err)
		return nil
	}

	sessionCompleted, err := env.SessionCompleted()
	if err != nil {
		c.skipContractViolation(msg, err)
		return nil
	}

	session := &entities.SessionResult{
		UserID:    sessionCompleted.UserID,
		Topics:    sessionCompleted.Topics,
		Questions: questionsFromContract(sessionCompleted.Questions),
		Answers:   answersFromContract(sessionCompleted.Answers),
		Status:    entities.SessionStatus(sessionCompleted.Status),
		Score:     sessionCompleted.Score,
	}

	reportID, err := dedupID(msg)
	if err != nil {
		// Недостижимо на практике: порт читает метаданные раньше обработчика.
		return errors.Wrapf(stderrors.Join(entities.ErrInternal, err),
			"read message metadata, user_id %s", session.UserID)
	}

	ctx := tracer.ExtractNATS(context.Background(), msg)

	if err := c.service.ProcessSessionResult(ctx, session, reportID); err != nil {
		return translateError(err, session.UserID)
	}

	return nil
}

// dedupID строит ключ идемпотентной публикации из метаданных сообщения:
// стрим, порядковый номер и время публикации. Повторная доставка того же
// сообщения даёт тот же ключ — второй отчёт не публикуется.
func dedupID(msg *nats.Msg) (string, error) {
	md, err := msg.Metadata()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%s#%d@%d", md.Stream, md.Sequence.Stream, md.Timestamp.UnixNano()), nil
}

// translateError готовит ошибку cases для порта: окончательная (IsFinal)
// соединяется с маркером ErrTerminal — порт подтверждает без повторной
// доставки, — иная возвращается как есть — порт повторяет. user_id —
// технический идентификатор: по записи порта видно, чей отчёт не доставлен.
func translateError(err error, userID string) error {
	err = errors.Wrapf(err, "ProcessSessionResult failure, user_id %s", userID)
	if entities.IsFinal(err) {
		return stderrors.Join(natsport.ErrTerminal, err)
	}

	return err
}

// skipContractViolation регистрирует событие, нарушающее контракт, без
// повторной доставки: обработчик возвращает nil, подтверждает порт. Причина —
// ошибка пакета контракта, тело сообщения в журнал не попадает.
func (c *Consumer) skipContractViolation(msg *nats.Msg, err error) {
	if errors.Is(err, eventsv1.ErrUnsupportedVersion) {
		slog.Warn("Skip event with unsupported version",
			slog.String("subject", msg.Subject),
			slog.String("reason", err.Error()))
	} else {
		slog.Error("Skip event violating the contract",
			slog.String("subject", msg.Subject),
			slog.String("reason", err.Error()))
	}
}

func questionsFromContract(questions []eventsv1.Question) []entities.Question {
	result := make([]entities.Question, 0, len(questions))
	for _, question := range questions {
		result = append(result, entities.Question{
			QuestionID: question.QuestionID,
			Subject:    question.Subject,
		})
	}
	return result
}

func answersFromContract(answers []eventsv1.Answer) []entities.Answer {
	result := make([]entities.Answer, 0, len(answers))
	for _, answer := range answers {
		result = append(result, entities.Answer{
			QuestionID: answer.QuestionID,
			Selections: answer.Selections,
		})
	}
	return result
}
