package cases

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/parta4ok/kvs/reporting/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

type ReportingService struct {
	broker         MessageBroker
	representer    entities.Representer
	format         entities.Format
	asyncTimeout   time.Duration
	authClient     AuthClient
	questionClient QuestionClient

	tasks    chan func() error
	errChan  chan error
	stopChan chan struct{}

	workersLimit int

	once sync.Once
	wg   sync.WaitGroup
}

//nolint:funlen //ok
func NewReportingService(
	broker MessageBroker,
	representer entities.Representer,
	format string,
	authClient AuthClient,
	questionClient QuestionClient,
	workersLimit int,
	queueLimit int,
	asyncTimeout time.Duration,
) (*ReportingService, error) {
	if broker == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "broker not set")
	}

	if representer == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "representer not set")
	}

	if format == "" {
		return nil, errors.Wrap(entities.ErrInvalidParam, "format not set")
	}

	if authClient == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "auth client not set")
	}

	if questionClient == nil {
		return nil, errors.Wrap(entities.ErrInvalidParam, "question client not set")
	}

	if workersLimit == 0 {
		return nil, errors.Wrap(entities.ErrInvalidParam, "workers limit must be greater than 0")
	}

	if queueLimit == 0 {
		return nil, errors.Wrap(entities.ErrInvalidParam, "queue limit must be greater than 0")
	}

	if asyncTimeout < time.Second {
		asyncTimeout = time.Second
	}

	service := &ReportingService{
		broker:         broker,
		representer:    representer,
		format:         entities.Format(format),
		authClient:     authClient,
		questionClient: questionClient,
		workersLimit:   workersLimit,
		asyncTimeout:   asyncTimeout,

		tasks:    make(chan func() error, queueLimit),
		errChan:  make(chan error, queueLimit),
		stopChan: make(chan struct{}),

		wg: sync.WaitGroup{},
	}

	for range service.workersLimit {
		service.wg.Go(service.Worker)
	}

	go service.errorHandlerStart()

	return service, nil
}

func (service *ReportingService) errorHandlerStart() {
	for err := range service.errChan {
		slog.Error("error message", "error", err.Error())
	}
}

// runTask изолирует панику задачи от воркера: паника превращается в ошибку,
// которая уходит в общий канал ошибок, и цикл воркера продолжается.
func (service *ReportingService) runTask(task func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.Wrapf(entities.ErrInternal, "task panic: %v\n%s", r, debug.Stack())
		}
	}()

	return task()
}

func (service *ReportingService) Worker() {
	for {
		select {
		case task := <-service.tasks:
			if err := service.runTask(task); err != nil {
				service.errChan <- err
			}
		case <-service.stopChan:
			service.drainTasks()
			return
		}
	}
}

// drainTasks дорабатывает задачи, уже стоящие в очереди на момент остановки.
// Выход по пустой очереди, а не ожидание новых продюсеров — Stop не зависает.
func (service *ReportingService) drainTasks() {
	for {
		select {
		case task := <-service.tasks:
			if err := service.runTask(task); err != nil {
				service.errChan <- err
			}
		default:
			return
		}
	}
}

// stopping нужна продюсеру до select на отправку: в select с двумя готовыми
// ветками отправка выигрывает у закрытого stopChan с вероятностью 1/2, и задача
// была бы принята в остановленный сервис.
func (service *ReportingService) stopping() bool {
	select {
	case <-service.stopChan:
		return true
	default:
		return false
	}
}

func (service *ReportingService) Stop() error {
	stopped := false
	service.once.Do(func() {
		close(service.stopChan)

		service.wg.Wait()

		// Продюсер, прошедший проверку stopping до закрытия stopChan, может
		// поставить задачу в гонке, когда воркеры уже вышли — дорабатываем её здесь.
		service.drainTasks()

		close(service.errChan)
		stopped = true
	})

	if !stopped {
		return errors.Wrap(entities.ErrReportingServiceStopped, "service already stopped")
	}

	return nil
}

//nolint:funlen //ok
func (service *ReportingService) GetPassedTopicsByGroups(ctx context.Context, mentorID string,
) error {
	ctx, span, cancel := tracer.Start(ctx, "GetPassedTopicsByGroups")
	defer cancel()
	detachedCtx := tracer.Detach(ctx)

	fn := func() error {
		ctx, cancel := context.WithTimeout(detachedCtx, service.asyncTimeout)
		defer cancel()

		students, err := service.authClient.GetMentorGroups(ctx, mentorID)
		if err != nil {
			slog.Error("GetMentorGroups", "error", err.Error())
			return errors.Wrap(err, "get mentor group with auth client failure")
		}

		studentsIDs := make([]string, 0, len(students))
		for _, student := range students {
			studentsIDs = append(studentsIDs, student.ID)
		}

		passedTopics, err := service.questionClient.GetPassedStudentsTopics(ctx, studentsIDs)
		if err != nil {
			slog.Error("get passed topics by students ids with question client failure",
				"error", err.Error())
			return errors.Wrap(err, "get passed topics by students ids with question client failure")
		}

		for i := range students {
			students[i].PassedTopics = passedTopics[students[i].ID]
		}

		recipient, err := service.authClient.GetUserByID(ctx, mentorID)
		if err != nil {
			slog.Error("get user by id with auth client failure", "error", err.Error())
			return errors.Wrap(err, "get user by id with auth client failure")
		}

		var report entities.Report
		passedTopicsReport, err := entities.NewPassedTopicsReport(students)
		if err != nil {
			slog.Error("creating new report about passed topics by groups", "error", err.Error())
			return errors.Wrap(err, "creating new report about passed topics by groups")
		}

		report = passedTopicsReport

		return service.eventProcessing(ctx, report, recipient, "")
	}

	if service.stopping() {
		err := entities.ErrReportingServiceStopped
		span.SetError(err)
		slog.Error("GetPassedTopicsByGroups", "error", err.Error())
		return errors.Wrap(err, "GetPassedTopicsByGroups")
	}

	select {
	case service.tasks <- fn:
	case <-service.stopChan:
		err := entities.ErrReportingServiceStopped
		span.SetError(err)
		slog.Error("GetPassedTopicsByGroups", "error", err.Error())
		return errors.Wrap(err, "GetPassedTopicsByGroups")
	default:
		// Очередь заполнена: HTTP-запросу отказываем сразу; потребитель NATS
		// (DeliverySessionResult) остаётся блокирующим — противодавление.
		err := entities.ErrServiceUnavailable
		span.SetError(err)
		slog.Error("GetPassedTopicsByGroups", "error", err.Error())
		return errors.Wrap(err, "GetPassedTopicsByGroups")
	}

	return nil
}

//nolint:funlen //ok
func (service *ReportingService) DeliverySessionResult(
	ctx context.Context,
	session *entities.SessionResult,
) error {
	ctx, span, cancel := tracer.Start(ctx, "DeliverySessionResult")
	defer cancel()
	detachedCtx := tracer.Detach(ctx)

	fn := func() error {
		ctx, cancel := context.WithTimeout(detachedCtx, service.asyncTimeout)
		defer cancel()

		linkedUsers, err := service.authClient.GetLinkedUsers(ctx, session.UserID)
		if err != nil {
			// ErrNotFound — у студента нет ментора: отчёт не формируется,
			// задача завершается без ошибки.
			if errors.Is(err, entities.ErrNotFound) {
				slog.Warn("student has no recipient, session report skipped",
					"user_id", session.UserID)
				return nil
			}

			slog.Error("get linked users with auth client failure", "error", err.Error())
			return errors.Wrap(err, "get linked users with auth client failure")
		}

		groupTitle, err := service.authClient.GetGroupTitleByID(ctx, linkedUsers.Student.GroupID)
		if err != nil {
			slog.Error("get group title by group id", "error", err.Error())
			return errors.Wrap(err, "get group title by group id")
		}

		recipient := linkedUsers.Mentor

		var report entities.Report

		sessionResultReport, err := entities.NewSessionResult(
			linkedUsers.Student.ID,
			linkedUsers.Student.Fullname,
			groupTitle,
			session.Topics,
			session.Questions,
			session.Answers,
			session.Status,
			session.Score,
		)
		if err != nil {
			slog.Error("creature new session result failure", "error", err.Error())
			return errors.Wrap(err, "creature new session result failure")
		}
		if sessionResultReport == nil {
			err := entities.ErrInternal
			slog.Error("sessionResultReport creature was failed", "error", err.Error())
			return errors.Wrap(err, "sessionResultReport creature was failed")
		}

		report = sessionResultReport

		return service.eventProcessing(ctx, report, recipient, "")
	}

	if service.stopping() {
		err := entities.ErrReportingServiceStopped
		span.SetError(err)
		slog.Error("DeliverySessionResult", "error", err.Error())
		return errors.Wrap(err, "DeliverySessionResult")
	}

	select {
	case service.tasks <- fn:
	case <-service.stopChan:
		err := entities.ErrReportingServiceStopped
		span.SetError(err)
		slog.Error("DeliverySessionResult", "error", err.Error())
		return errors.Wrap(err, "DeliverySessionResult")
	}

	return nil
}

func (service *ReportingService) eventProcessing(
	ctx context.Context,
	report entities.Report,
	recipient *entities.User,
	reportID string) error {
	report.SetMessageType()

	message, err := service.representer.ConvertToFormat(service.format, report)
	if err != nil {
		slog.Error(fmt.Sprintf("convert to format %s was failed", service.format), "error", err.Error())
		return errors.Wrapf(err, "convert to format %s was failed", service.format)
	}

	concreteEvent, err := entities.NewBaseEvent(report.Kind(), service.format, message, recipient)
	if err != nil {
		slog.Error("new base event creature was failed", "error", err.Error())
		return errors.Wrap(err, "new base event creature was failed")
	}

	if reportID != "" {
		concreteEvent.SetDedupID(reportID)
	}

	if err = service.broker.ReportEvent(ctx, concreteEvent); err != nil {
		slog.Error("sending report event was failed", "error", err.Error())
		return errors.Wrap(err, "sending report event was failed")
	}

	return nil
}
