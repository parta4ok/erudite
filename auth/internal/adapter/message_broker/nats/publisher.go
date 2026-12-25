package nats

import (
	"context"
	"log/slog"

	"github.com/parta4ok/kvs/auth/internal/cases/common"
	"github.com/parta4ok/kvs/auth/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"

	"github.com/pkg/errors"
)

var (
	_ common.MessageBroker = (*Publisher)(nil)
	_ messagePublisher     = (*publisher.Publisher)(nil)
)

// messagePublisher — шов для тестов: адаптеру достаточно публиковать байты на субъект.
type messagePublisher interface {
	Publish(ctx context.Context, subject string, message []byte,
		opts ...publisher.PublishOpt) error
}

type Publisher struct {
	pub messagePublisher
}

func NewPublisher(pub messagePublisher) (*Publisher, error) {
	return &Publisher{
		pub: pub,
	}, nil
}

func (p *Publisher) SendEvent(ctx context.Context, event entities.Event) error {
	ctx, span, cancel := tracer.Start(ctx, "SendEventToNatsSpan")
	defer cancel()

	slog.Info("Publisher: DynamicRegistrationEvent started")

	// Журнал — только kind: в полезной нагрузке код регистрации и контакты.
	slog.Info("new registration event", slog.String("kind", event.Kind().String()))

	env, err := eventsv1.NewEnvelope(eventsv1.DynamicRegistrationStartedEventType,
		eventsv1.DynamicRegistrationStarted{
			Content: string(event.Payload()),
			Recipient: eventsv1.Recipient{
				ID:       event.Recipient().UserID,
				Contacts: event.Recipient().Contacts,
			},
		})
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "failed to marshal payload: %v", err)
		slog.Error("failed to marshal payload", "error", err.Error())
		span.SetError(err)
		return err
	}

	message, err := eventsv1.Marshal(env)
	if err != nil {
		err = errors.Wrapf(entities.ErrInternal, "failed to marshal payload: %v", err)
		slog.Error("failed to marshal payload", "error", err.Error())
		span.SetError(err)
		return err
	}

	if err = p.pub.Publish(ctx, eventsv1.ReportShortPasswordSubject, message); err != nil {
		if errors.Is(err, publisher.ErrInternal) {
			err = errors.Wrapf(entities.ErrInternal, "publish failure: %v", err)
		}

		if errors.Is(err, publisher.ErrInvalidParam) {
			err = errors.Wrapf(entities.ErrInvalidParam, "publish failure: %v", err)
		}
		slog.Error("publish failure", "error", err.Error())
		span.SetError(err)
		return err
	}

	return nil
}
