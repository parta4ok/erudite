package nats

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/parta4ok/kvs/toolkit/pkg/broker/nats/connopt"
	toolkitport "github.com/parta4ok/kvs/toolkit/pkg/port"
	"github.com/pkg/errors"
)

var _ toolkitport.BasePort = (*Port)(nil)

var (
	ErrInvalidParam = errors.New("invalid param")
	ErrInternal     = errors.New("internal error")
	// ErrTerminal — маркер протокола «порт ↔ обработчик»: ошибка с ним
	// в цепочке подтверждается без повторной доставки.
	ErrTerminal = errors.New("terminal error")
)

// retryDelays — пауза повторной доставки после неудачной попытки n
// (retryDelays[n-1]); после исчерпания списка повторяется последняя.
// Предела попыток нет: отчёт не теряется при простое зависимости.
var retryDelays = []time.Duration{
	5 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
}

const (
	defaultFetchTimeout = time.Second
	fetchRetryPause     = time.Second
)

// Handler обрабатывает выбранное сообщение; серверу отвечает порт по исходу:
// nil и ошибка с ErrTerminal подтверждают, иная ошибка переносит доставку
// на паузу retryDelays.
type Handler func(msg *nats.Msg) error

type Config struct {
	Conn         string
	Stream       string
	Durable      string
	Subject      string
	FetchTimeout time.Duration
}

type Port struct {
	cfg      Config
	portType string
	handler  Handler
	connOpts []nats.Option

	// Соединение пишет горутина Start, читают Ready и Stop — доступ через atomic.
	nc atomic.Pointer[nats.Conn]
	// Подписку пишет Start, читают consume и Stop — доступ через atomic.
	subscription atomic.Pointer[nats.Subscription]

	// inflight — токен «обработчик не работает»; Stop ждёт его наличия,
	// чтобы сообщение, выбранное до отписки, доработало и подтвердилось.
	inflight chan struct{}
}

type Option func(*Port)

func WithHandler(h Handler) Option {
	return func(p *Port) { p.handler = h }
}

func WithType(portType string) Option {
	return func(p *Port) { p.portType = portType }
}

func WithConnOptions(opts ...nats.Option) Option {
	return func(p *Port) { p.connOpts = opts }
}

func NewPort(cfg Config, opts ...Option) (*Port, error) {
	if cfg.Conn == "" {
		return nil, errors.WithMessage(ErrInvalidParam, "conn not set")
	}

	if cfg.Subject == "" {
		return nil, errors.WithMessage(ErrInvalidParam, "subject not set")
	}

	if cfg.Stream == "" {
		return nil, errors.WithMessage(ErrInvalidParam, "stream not set")
	}

	if cfg.Durable == "" {
		return nil, errors.WithMessage(ErrInvalidParam, "durable consumer name not set")
	}

	if cfg.FetchTimeout == 0 {
		cfg.FetchTimeout = defaultFetchTimeout
	}

	p := &Port{
		cfg:      cfg,
		portType: "nats_consumer",
		inflight: make(chan struct{}, 1),
	}
	p.inflight <- struct{}{}

	for _, opt := range opts {
		opt(p)
	}

	if p.handler == nil {
		return nil, errors.WithMessage(ErrInvalidParam, "handler not set")
	}

	return p, nil
}

func (p *Port) Start(ctx context.Context) error {
	nc, err := nats.Connect(p.cfg.Conn, connopt.WithBase(p.connOpts...)...)
	if err != nil {
		return errors.Wrapf(err, "nats connect failure")
	}
	p.nc.Store(nc)
	// Соединение закрывает Start: Stop лишь отписывается и ждёт обработчик,
	// подтверждение сообщения, выбранного до отписки, успевает уйти до закрытия.
	defer func() {
		nc.Close()
		p.nc.Store(nil)
	}()

	js, err := nc.JetStream()
	if err != nil {
		return errors.Wrapf(err, "jetstream context failure")
	}

	sub, err := js.PullSubscribe(p.cfg.Subject, p.cfg.Durable,
		nats.Bind(p.cfg.Stream, p.cfg.Durable))
	if err != nil {
		return errors.Wrapf(err, "pull subscribe failure")
	}
	p.subscription.Store(sub)

	slog.Info("nats consumer started", "type", p.portType, "subject", p.cfg.Subject)

	return p.consume(ctx)
}

func (p *Port) consume(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		msgs, err := p.subscription.Load().Fetch(1, nats.MaxWait(p.cfg.FetchTimeout))
		if err != nil {
			if errors.Is(err, nats.ErrTimeout) {
				continue
			}
			if ctx.Err() != nil || errors.Is(err, nats.ErrBadSubscription) {
				return nil //nolint:nilerr //ok - ctx cancelled or unsubscribed, graceful stop
			}
			slog.Error("nats fetch failure", "type", p.portType, "error", err.Error())
			// Без соединения Fetch падает мгновенно — пауза, чтобы цикл не
			// крутился и не заливал лог; после переподключения выборка продолжается.
			if !sleepCtx(ctx, fetchRetryPause) {
				return nil //nolint:nilerr //ok - ctx cancelled while waiting, graceful stop
			}
			continue
		}

		for _, msg := range msgs {
			<-p.inflight
			err := p.handler(msg)
			p.settle(msg, err)
			p.inflight <- struct{}{}
		}
	}
}

// delivery — ответ серверу за выбранное сообщение; *nats.Msg реализует.
type delivery interface {
	Metadata() (*nats.MsgMetadata, error)
	Ack(opts ...nats.AckOpt) error
	NakWithDelay(delay time.Duration, opts ...nats.AckOpt) error
}

var _ delivery = (*nats.Msg)(nil)

// settle отвечает серверу по исходу обработчика: nil — подтверждение без
// записи; ошибка с ErrTerminal — подтверждение и Error; иная ошибка —
// NakWithDelay с паузой retryDelay и Warn.
func (p *Port) settle(d delivery, err error) {
	if err == nil {
		p.ack(d)
		return
	}

	attempt := attemptOf(d)

	if errors.Is(err, ErrTerminal) {
		slog.Error("terminal processing failure",
			"type", p.portType,
			"subject", p.cfg.Subject,
			"reason", err.Error(),
			"attempt", attempt)
		p.ack(d)
		return
	}

	pause := p.retryDelay(attempt)
	slog.Warn("message processing failed, retry scheduled",
		"type", p.portType,
		"subject", p.cfg.Subject,
		"reason", err.Error(),
		"attempt", attempt,
		"pause", pause)
	if nakErr := d.NakWithDelay(pause); nakErr != nil {
		slog.Error("nats nak failure", "type", p.portType, "error", nakErr.Error())
	}
}

func (p *Port) ack(d delivery) {
	if err := d.Ack(); err != nil {
		slog.Error("nats ack failure", "type", p.portType, "error", err.Error())
	}
}

// attemptOf — номер доставки сообщения; ошибка чтения метаданных считается
// первой попыткой.
func attemptOf(d delivery) uint64 {
	md, err := d.Metadata()
	if err != nil || md == nil {
		return 1
	}
	return md.NumDelivered
}

// retryDelay — пауза повторной доставки после неудачной попытки attempt;
// за концом retryDelays — последняя, попыткам нет предела.
func (p *Port) retryDelay(attempt uint64) time.Duration {
	if attempt == 0 {
		attempt = 1
	}
	if attempt > uint64(len(retryDelays)) {
		attempt = uint64(len(retryDelays))
	}
	return retryDelays[attempt-1]
}

// sleepCtx ждёт d, но при отмене ctx выходит сразу; false — контекст отменён.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Stop отписывается — выборка прекращается сразу, — затем ждёт выхода
// обработчика не дольше ctx: сообщение, выбранное до отписки, обрабатывается
// и подтверждается. Соединение закрывает Start на выходе.
func (p *Port) Stop(ctx context.Context) error {
	if sub := p.subscription.Load(); sub != nil {
		// Отписка по закрытому соединению — не ошибка остановки: соединение
		// закрывает Start на выходе, выборки по нему уже нет.
		if err := sub.Unsubscribe(); err != nil && !errors.Is(err, nats.ErrConnectionClosed) {
			slog.Error("nats unsubscribe failure", "type", p.portType, "error", err.Error())
		}
	}

	select {
	case <-p.inflight:
		p.inflight <- struct{}{}
	case <-ctx.Done():
		// Таймаут остановки: обработчик дорабатывает в Start (RunAndAwait ждёт
		// его возврата) и успевает подтвердить сообщение; повторная доставка
		// после запуска — только если процесс завершился, не дождавшись обработчика.
	}

	return nil
}

func (p *Port) Ready(_ context.Context) error {
	nc := p.nc.Load()
	if nc == nil || !nc.IsConnected() {
		return errors.WithMessage(ErrInternal, "nats connection is not established")
	}
	return nil
}

func (p *Port) Type() string {
	return p.portType
}
