package port

import (
	"context"

	"github.com/parta4ok/kvs/reporting/internal/entities"
)

//go:generate mockgen -source=service.go -destination=./testdata/service.go -package=testdata
type Service interface {
	ProcessSessionResult(ctx context.Context, session *entities.SessionResult, reportID string) error
	GetPassedTopicsByGroups(ctx context.Context, mentorID string) error
	// Stop останавливает сервис: очередь задач HTTP-пути дорабатывается
	// (приложение вызывает Stop после остановки портов).
	Stop() error
}
