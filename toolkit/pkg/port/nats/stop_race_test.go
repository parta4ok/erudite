//go:build KVS_TEST_CONCURRENT

package nats

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// 50a.21: Stop читает p.subscription без синхронизации, пока Start пишет —
// гонка данных. Присваивание подписки параллельно со Stop: Unsubscribe по
// подписке без соединения возвращает ErrConnectionClosed, стоп это терпит.
func TestPort_StopConcurrentWithSubscriptionAssignment(t *testing.T) {
	p, err := NewPort(Config{
		Conn:    "nats://stop.race",
		Stream:  "stop_race_stream",
		Durable: "stop_race_durable",
		Subject: "stop.race",
	}, WithHandler(func(_ *nats.Msg) error { return nil }))
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			p.subscription.Store(&nats.Subscription{})
		}()
		go func() {
			defer wg.Done()
			_ = p.Stop(ctx)
		}()
	}
	wg.Wait()
}
