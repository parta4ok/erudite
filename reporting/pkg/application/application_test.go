package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeRunner struct {
	runErr error
	calls  int
}

func (f *fakeRunner) RunAndAwait(context.Context) error {
	f.calls++
	return f.runErr
}

type fakeStopper struct {
	calls int
}

func (f *fakeStopper) Stop() error {
	f.calls++
	return nil
}

// RD «Отчёт по пройденным темам дорабатывается при остановке»: «Запрос
// получен перед остановкой» (звено приложения): Stop сервиса вызван один раз
// после возврата RunAndAwait — и при успешном возврате, и при ошибке запуска.
func TestRunAndStop_StopsServiceOnce(t *testing.T) {
	t.Parallel()

	t.Run("run success", func(t *testing.T) {
		t.Parallel()

		app := &fakeRunner{}
		svc := &fakeStopper{}

		err := runAndStop(context.Background(), app, svc)

		require.NoError(t, err)
		require.Equal(t, 1, app.calls)
		require.Equal(t, 1, svc.calls, "Stop must be called exactly once after RunAndAwait")
	})

	t.Run("run failure", func(t *testing.T) {
		t.Parallel()

		runErr := errors.New("port failed")
		app := &fakeRunner{runErr: runErr}
		svc := &fakeStopper{}

		err := runAndStop(context.Background(), app, svc)

		require.ErrorIs(t, err, runErr, "run error must propagate")
		require.Equal(t, 1, svc.calls, "Stop must be called even when RunAndAwait fails")
	})
}
