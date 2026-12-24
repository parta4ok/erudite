package publisher

import (
	"context"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// fakeJS захватывает сообщение из PublishMsg: Publish больше ничего из
// JetStreamContext не вызывает.
type fakeJS struct {
	nats.JetStreamContext

	msg *nats.Msg
}

func (f *fakeJS) PublishMsg(m *nats.Msg, _ ...nats.PubOpt) (*nats.PubAck, error) {
	f.msg = m
	return &nats.PubAck{Stream: "test", Sequence: 1}, nil
}

// RD «Один отчёт на сообщение» (D6): опция WithMsgID доходит до публикации —
// сообщение уходит в JetStream с заголовком Nats-Msg-Id.
func TestPublish_WithMsgID(t *testing.T) {
	js := &fakeJS{}
	pub := &Publisher{conn: js}
	const key = "session_stream#42@1735046400"

	err := pub.Publish(context.Background(), "report.session_result", []byte("report"),
		WithMsgID(key))

	require.NoError(t, err)
	require.Equal(t, key, js.msg.Header.Get(nats.MsgIdHdr))
}

// Вызов без опций не меняется: заголовок ключа сообщения не ставится.
func TestPublish_WithoutOpts(t *testing.T) {
	js := &fakeJS{}
	pub := &Publisher{conn: js}

	err := pub.Publish(context.Background(), "report.session_result", []byte("report"))

	require.NoError(t, err)
	require.Empty(t, js.msg.Header.Get(nats.MsgIdHdr))
}
