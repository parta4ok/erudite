package publisher

import (
	"context"
	"log/slog"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/connopt"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

var (
	ErrInvalidParam = errors.New("invalid param")
	ErrInternal     = errors.New("internal error")
)

type Publisher struct {
	conn nats.JetStreamContext
	nc   *nats.Conn
}

func NewPublisher(natsUrl string, opts ...nats.Option) (*Publisher, error) {
	if natsUrl == "" {
		return nil, errors.Wrap(ErrInvalidParam, "nats url is empty")
	}

	conn, err := nats.Connect(natsUrl, connopt.WithBase(opts...)...)
	if err != nil {
		return nil, errors.Wrapf(ErrInternal, "connection err: %v", err)
	}

	js, err := conn.JetStream()
	if err != nil {
		return nil, errors.Wrapf(ErrInternal, "jetstream creating failure: %v", err)
	}

	return &Publisher{
		conn: js,
		nc:   conn,
	}, nil
}

func (publisher *Publisher) Ready(_ context.Context) error {
	if !publisher.nc.IsConnected() {
		return errors.Wrap(ErrInternal, "nats connection is not established")
	}
	return nil
}

// PublishOpt настраивает одно публикуемое сообщение.
type PublishOpt func(*nats.Msg)

// WithMsgID задаёт заголовок Nats-Msg-Id: сервер отбрасывает повтор ключа
// в пределах окна дедупа стрима.
func WithMsgID(id string) PublishOpt {
	return func(msg *nats.Msg) {
		if msg.Header == nil {
			msg.Header = nats.Header{}
		}
		msg.Header.Set(nats.MsgIdHdr, id)
	}
}

func (publisher *Publisher) Publish(ctx context.Context, subject string, message []byte,
	opts ...PublishOpt,
) error {
	slog.Info("Publisher get event for publish in stream",
		slog.String("subject", subject),
		slog.Int("message_size", len(message)))

	select {
	case <-ctx.Done():
		slog.Error("Context already cancelled before publish")
		return errors.Wrapf(ErrInternal, "context cancelled: %v", ctx.Err())
	default:
	}

	slog.Info("About to publish message via JetStream")
	msg := &nats.Msg{
		Subject: subject,
		Data:    message,
	}

	tracer.InjectNATS(ctx, msg)

	for _, opt := range opts {
		opt(msg)
	}

	ack, err := publisher.conn.PublishMsg(msg, nats.Context(ctx))
	if err != nil {
		slog.Error("JetStream publish failed", slog.String("error", err.Error()))
		return errors.Wrapf(ErrInternal, "failed to publish message: %v", err)
	}

	slog.Info("Message published successfully",
		slog.String("stream", ack.Stream),
		slog.Uint64("sequence", ack.Sequence))
	return nil
}
