package nats

import (
	"context"
	"log/slog"
	"strings"

	"github.com/parta4ok/kvs/reporting/internal/cases"
	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/publisher"
	eventsv1 "github.com/parta4ok/kvs/toolkit/pkg/events/v1"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"

	"github.com/pkg/errors"
)

var (
	_ cases.MessageBroker = (*Publisher)(nil)
	_ messagePublisher    = (*publisher.Publisher)(nil)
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

func (p *Publisher) ReportEvent(ctx context.Context, event entities.Event) error {
	ctx, span, cancel := tracer.Start(ctx, "NATSReportEventSpan")
	defer cancel()

	kind := strings.TrimPrefix(event.Kind().String(), entities.ReportType+".")
	subject, err := reportSubject(kind)
	if err != nil {
		slog.Error("unknown report kind", "error", err.Error())
		span.SetError(err)
		return err
	}

	// Журнал издателя — только kind: в отчёте персональные данные студента.
	slog.Info("Publisher: report event started", slog.String("kind", kind))

	env, err := eventsv1.NewEnvelope(eventsv1.ReportReadyEventType, eventsv1.ReportReady{
		Kind:    kind,
		Format:  eventsv1.FormatHTML,
		Content: string(event.Payload()),
		Recipient: eventsv1.Recipient{
			ID:       event.Recipient().ID,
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

	pubOpts := make([]publisher.PublishOpt, 0, 1)
	if id := event.DedupID(); id != "" {
		pubOpts = append(pubOpts, publisher.WithMsgID(id))
	}

	if err = p.pub.Publish(ctx, subject, message, pubOpts...); err != nil {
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

// reportSubject возвращает субъект события готовности отчёта по контрактному kind:
// субъекты контракта не содержат персональных данных.
func reportSubject(kind string) (string, error) {
	switch kind {
	case eventsv1.KindSessionResult:
		return eventsv1.ReportSessionResultSubject, nil
	case eventsv1.KindPassedTopics:
		return eventsv1.ReportPassedTopicsSubject, nil
	default:
		return "", errors.Wrapf(entities.ErrInvalidParam, "unknown report kind %q", kind)
	}
}
