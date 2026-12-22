package health

import (
	"context"
	"net/http"
	"time"

	toolkitport "github.com/parta4ok/kvs/toolkit/pkg/port"
	"github.com/pkg/errors"
)

var _ toolkitport.BasePort = (*Port)(nil)

var (
	ErrInvalidParam          = errors.New("invalid param")
	ErrDependencyUnavailable = errors.New("dependency unavailable")
)

// Check — именованная проверка зависимости: непустая ошибка — зависимость недоступна.
type Check struct {
	Name  string
	Check func(ctx context.Context) error
}

type Config struct {
	Addr    string        // :8060
	Timeout time.Duration // 5s
}

type Port struct{}

func New(_ Config, _ ...Check) (*Port, error) {
	panic("not implemented")
}

func (p *Port) Start(_ context.Context) error {
	panic("not implemented")
}

func (p *Port) Stop(_ context.Context) error {
	panic("not implemented")
}

func (p *Port) handler() http.Handler {
	panic("not implemented")
}

func NewLiveProbe(_ string) func(ctx context.Context) error {
	panic("not implemented")
}
