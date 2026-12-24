package client_test

import (
	"context"
	"errors"
	"net"
	"testing"

	authv1 "github.com/parta4ok/kvs/api/grpc/v1"
	client "github.com/parta4ok/kvs/toolkit/pkg/auth/client"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

// fakeAuthServer отвечает на Introspect фиксированным ответом.
type fakeAuthServer struct {
	authv1.UnimplementedAuthServiceServer
}

func (s *fakeAuthServer) Introspect(
	context.Context, *authv1.IntrospectRequest,
) (*authv1.IntrospectResponse, error) {
	return &authv1.IntrospectResponse{
		Claims: &authv1.UserClaims{Subject: "user-1"},
	}, nil
}

// serveFakeAuth поднимает fake auth на локальном TCP-листенере и возвращает адрес.
func serveFakeAuth(t *testing.T) string {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, &fakeAuthServer{})
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)

	return lis.Addr().String()
}

func introspect(t *testing.T, c *client.AuthClient) {
	t.Helper()

	resp, err := c.Introspect(context.Background(), &authv1.IntrospectRequest{Token: "token"})

	require.NoError(t, err)
	require.Equal(t, "user-1", resp.GetClaims().GetSubject())
}

// ao3: умолчания (insecure credentials, tracer-интерцептор) подставляются
// всегда — без опций, с опцией и при перекрытии умолчания вызывающим.
func TestNew_Defaults(t *testing.T) {
	t.Parallel()

	c, err := client.New(serveFakeAuth(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	introspect(t, c)
}

func TestNew_OptionKeepsDefaults(t *testing.T) {
	t.Parallel()

	// Единственная опция вызывающего — user-agent; учётные данные не переданы.
	c, err := client.New(serveFakeAuth(t), grpc.WithUserAgent("kvs-test"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	introspect(t, c)
}

func TestNew_OptionOverridesDefault(t *testing.T) {
	t.Parallel()

	sentinel := errSentinel{}
	override := func(
		context.Context, string, any, any, *grpc.ClientConn,
		grpc.UnaryInvoker, ...grpc.CallOption,
	) error {
		return sentinel
	}

	// Свой unary-интерцептор применяется после умолчания и перекрывает его.
	c, err := client.New("127.0.0.1:1", grpc.WithUnaryInterceptor(override))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })

	_, err = c.Introspect(context.Background(), &authv1.IntrospectRequest{Token: "token"})
	require.ErrorIs(t, err, sentinel)
}

type errSentinel struct{}

func (errSentinel) Error() string { return "caller interceptor override" }

// rw2: ошибка соединения — sentinel в пакете, ошибка dial — в цепочке ошибок.
func TestNew_ConnectionError(t *testing.T) {
	t.Parallel()

	c, err := client.New("%zz") // некорректный target — детерминированный отказ dial

	require.Nil(t, c)
	require.ErrorIs(t, err, client.ErrConnection)

	cause := errors.Unwrap(errors.Unwrap(err))
	require.NotNil(t, cause)
	require.NotEqual(t, client.ErrConnection.Error(), cause.Error())
}
