package nats

import (
	"context"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	port "github.com/parta4ok/kvs/reporting/internal/port"
	"github.com/parta4ok/kvs/toolkit/pkg/events/v1"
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

func (c *Consumer) HandleMessage(msg *nats.Msg) {
	slog.Info("Received message", slog.String("subject", msg.Subject))

	if err := c.processEvent(msg); err != nil {
		slog.Error("Failed to process event",
			slog.String("subject", msg.Subject),
			slog.String("error", err.Error()))
	}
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

	ctx := tracer.ExtractNATS(context.Background(), msg)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := c.service.ProcessSessionResult(ctx, &entities.SessionResult{
		UserID:    sessionCompleted.UserID,
		Topics:    sessionCompleted.Topics,
		Questions: questionsFromContract(sessionCompleted.Questions),
		Answers:   answersFromContract(sessionCompleted.Answers),
		Status:    entities.SessionStatus(sessionCompleted.Status),
		Score:     sessionCompleted.Score,
	}, ""); err != nil {
		if nakErr := msg.Nak(); nakErr != nil {
			slog.Error("Failed to nak business message", "error", nakErr.Error())
		}
		return errors.Wrap(err, "ProcessSessionResult failure")
	}

	if ackErr := msg.Ack(); ackErr != nil {
		slog.Error("Failed to acknowledge processed message", "error", ackErr.Error())
	}

	return nil
}

// skipContractViolation подтверждает событие, нарушающее контракт, без повторной
// доставки. Причина — ошибка пакета контракта, тело сообщения в журнал не попадает.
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

	if ackErr := msg.Ack(); ackErr != nil {
		slog.Error("Failed to acknowledge skipped message",
			slog.String("subject", msg.Subject),
			slog.String("error", ackErr.Error()))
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
