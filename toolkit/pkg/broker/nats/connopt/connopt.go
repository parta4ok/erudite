// Package connopt содержит базовые опции соединения NATS, общие для
// публикатора (toolkit/pkg/broker/nats/publisher) и порта потребителя
// (toolkit/pkg/port/nats). Дефолтный бюджет nats.go (60 попыток по 2 с)
// исчерпывается за ~2 минуты простоя брокера, после чего соединение
// закрывается окончательно и Ready бессрочно сообщает деградацию — поэтому
// переподключения не ограничены, а события соединения журналируются.
package connopt

import (
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
)

const reconnectPause = 2 * time.Second

// WithBase возвращает опции соединения: базовые настройки переподключения и
// журналирования, затем переданные opts — они применяются последними и
// перекрывают базовые (например, паузу переподключения в тестах).
func WithBase(opts ...nats.Option) []nats.Option {
	all := make([]nats.Option, 0, 5+len(opts))
	all = append(all,
		nats.MaxReconnects(-1),
		nats.ReconnectWait(reconnectPause),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			if err != nil {
				slog.Warn("nats connection lost", slog.String("reason", err.Error()))
				return
			}
			slog.Info("nats connection closed by client")
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			slog.Info("nats connection restored", slog.String("url", nc.ConnectedUrlRedacted()))
		}),
		nats.ClosedHandler(func(nc *nats.Conn) {
			if err := nc.LastError(); err != nil {
				slog.Warn("nats connection closed", slog.String("reason", err.Error()))
				return
			}
			slog.Info("nats connection closed by client")
		}),
	)
	return append(all, opts...)
}
