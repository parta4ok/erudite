package nats

import (
	"context"
	"log/slog"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	port "github.com/parta4ok/kvs/notificationhub/internal/port"
	"github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

type Consumer struct {
	service port.MessageService
}

func NewConsumer(service port.MessageService) (*Consumer, error) {
	if service == nil {
		return nil, errors.Wrap(entities.ErrInternal, "service not set")
	}

	return &Consumer{service: service}, nil
}

// HandleMessage is passed to toolkit/pkg/port/nats.Port as the fetch handler.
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
		c.skipMessage(msg, err)
		return nil
	}

	var event entities.Event
	switch env.EventType {
	case eventsv1.ReportReadyEventType:
		event, err = reportReadyEvent(env)
	case eventsv1.DynamicRegistrationStartedEventType:
		event, err = dynamicRegistrationEvent(env)
	default:
		err = errors.Wrapf(eventsv1.ErrEventTypeMismatch,
			"event_type %q is not handled by notificationhub", env.EventType)
	}
	if err != nil {
		c.skipMessage(msg, err)
		return nil
	}

	ctx := tracer.ExtractNATS(context.Background(), msg)

	if err := c.service.SendMessage(ctx, event); err != nil {
		if nakErr := msg.Nak(); nakErr != nil {
			slog.Error("Failed to nak business message",
				slog.String("subject", msg.Subject),
				slog.String("error", nakErr.Error()))
		}
		return errors.Wrap(err, "send message failure")
	}

	if ackErr := msg.Ack(); ackErr != nil {
		slog.Error("Failed to acknowledge processed message",
			slog.String("subject", msg.Subject),
			slog.String("error", ackErr.Error()))
	}

	return nil
}

// skipMessage подтверждает событие без повторной доставки: у потребителя
// MaxDeliver = -1, повторная доставка неисправимой ошибки не изменит. Причина —
// ошибка контракта или домена, тело сообщения в журнал не попадает: в
// report_stream идут отчёты с ФИО и код регистрации.
func (c *Consumer) skipMessage(msg *nats.Msg, err error) {
	if errors.Is(err, eventsv1.ErrUnsupportedVersion) {
		slog.Warn("Skip event with unsupported version",
			slog.String("subject", msg.Subject),
			slog.String("reason", err.Error()))
	} else {
		slog.Error("Skip unprocessable event",
			slog.String("subject", msg.Subject),
			slog.String("reason", err.Error()))
	}

	if ackErr := msg.Ack(); ackErr != nil {
		slog.Error("Failed to acknowledge skipped message",
			slog.String("subject", msg.Subject),
			slog.String("error", ackErr.Error()))
	}
}

func reportReadyEvent(env eventsv1.Envelope) (entities.Event, error) {
	report, err := env.ReportReady()
	if err != nil {
		return nil, err
	}

	recipient, err := entities.NewUser(report.Recipient.ID, report.Recipient.Contacts)
	if err != nil {
		return nil, err
	}

	return entities.NewNormalEvent(report.Kind, report.Format, []byte(report.Content), recipient)
}

func dynamicRegistrationEvent(env eventsv1.Envelope) (entities.Event, error) {
	registration, err := env.DynamicRegistrationStarted()
	if err != nil {
		return nil, err
	}

	recipient, err := entities.NewUser(registration.Recipient.ID, registration.Recipient.Contacts)
	if err != nil {
		return nil, err
	}

	return entities.NewNormalEvent(
		entities.ReportShortPassword.String(),
		"text",
		[]byte(registration.Content),
		recipient,
	)
}
