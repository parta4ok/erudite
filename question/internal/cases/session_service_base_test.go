package cases_test

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/parta4ok/kvs/question/internal/cases"
	"github.com/parta4ok/kvs/question/internal/cases/testdata"
	"github.com/parta4ok/kvs/question/internal/entities"
	entitiesTestdata "github.com/parta4ok/kvs/question/internal/entities/testdata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"
)

var (
	ErrTest = errors.New("test error")
)

func TestNewSessionServiceBase_Success(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)

	require.NoError(t, err)
	require.NotNil(t, service)
}

func TestNewSessionServiceBase_WithCustomDuration(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)
	customDuration := time.Minute * 15

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator,
		cases.WithCustomRespondTime(customDuration))

	require.NoError(t, err)
	require.NotNil(t, service)
}

func TestNewSessionServiceBase_ValidationErrors(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	testCases := []struct {
		name          string
		setupMocks    func() (cases.Storage, entities.SessionStorage, entities.IDGenerator)
		expectedError string
	}{
		{
			name: "nil_storage",
			setupMocks: func() (cases.Storage, entities.SessionStorage, entities.IDGenerator) {
				return nil, sessionStorage, generator
			},
			expectedError: "storage not set",
		},
		{
			name: "nil_session_storage",
			setupMocks: func() (cases.Storage, entities.SessionStorage, entities.IDGenerator) {
				return storage, nil, generator
			},
			expectedError: "session storage not set",
		},
		{
			name: "nil_generator",
			setupMocks: func() (cases.Storage, entities.SessionStorage, entities.IDGenerator) {
				return storage, sessionStorage, nil
			},
			expectedError: "generator not set",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			storage, sessionStorage, generator := tc.setupMocks()

			service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)

			require.Error(t, err)
			require.Nil(t, service)
			require.Contains(t, err.Error(), tc.expectedError)
		})
	}
}

func TestSessionServiceBase_ShowTopics(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testCases := []struct {
		name       string
		setupMocks func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
			*entitiesTestdata.MockIDGenerator)
		expectedTopics []string
		expectedError  string
	}{
		{
			name: "success",
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				storage.EXPECT().GetTopics(gomock.Any()).Return([]string{"Go", "Databases"}, nil)

				return storage, sessionStorage, generator
			},
			expectedTopics: []string{"Go", "Databases"},
			expectedError:  "",
		},
		{
			name: "storage_error",
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				storage.EXPECT().GetTopics(gomock.Any()).Return(nil, errors.New("database error"))

				return storage, sessionStorage, generator
			},
			expectedTopics: nil,
			expectedError:  "GetTopics",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			storage, sessionStorage, generator := tc.setupMocks()

			service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
			require.NoError(t, err)

			ctx := context.Background()
			topics, err := service.ShowTopics(ctx)

			if tc.expectedError != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectedError)
				require.Nil(t, topics)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expectedTopics, topics)
			}
		})
	}
}

func TestSessionServiceBase_CreateSession(t *testing.T) {

	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testCases := []struct {
		name       string
		userID     string
		topics     []string
		setupMocks func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
			*entitiesTestdata.MockIDGenerator)
		expectedSessionID string
		expectedError     string
	}{
		{
			name:   "success",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
					[]string{"Go"}, 1).Return(false, nil)

				mockQuestion := entitiesTestdata.NewMockQuestion(ctrl)
				mockQuestion.EXPECT().ID().Return("1").AnyTimes()
				storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
					[]entities.Question{mockQuestion}, nil)

				storage.EXPECT().StoreSession(gomock.Any(), gomock.Any()).Return(nil)

				return storage, sessionStorage, generator
			},
			expectedSessionID: "123",
			expectedError:     "",
		},
		{
			name:   "daily_limit_reached",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
					[]string{"Go"}, 1).Return(true, nil)

				return storage, sessionStorage, generator
			},
			expectedSessionID: "0",
			expectedError:     "creating new session for this user",
		},
		{
			name:   "session_storage_error",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
					[]string{"Go"}, 1).Return(false, errors.New("storage error"))

				return storage, sessionStorage, generator
			},
			expectedSessionID: "0",
			expectedError:     "IsDailySessionLimitReached",
		},
		{
			name:   "get_questions_error",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(),
					"1", []string{"Go"}, 1).Return(false, nil)
				storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(nil,
					errors.New("questions error"))

				return storage, sessionStorage, generator
			},
			expectedSessionID: "0",
			expectedError:     "GetQuestions",
		},
		{
			name:   "store_session_error",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
					[]string{"Go"}, 1).Return(false, nil)

				mockQuestion := entitiesTestdata.NewMockQuestion(ctrl)
				mockQuestion.EXPECT().ID().Return("1").AnyTimes()
				storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
					[]entities.Question{mockQuestion}, nil)
				storage.EXPECT().StoreSession(gomock.Any(), gomock.Any()).Return(
					errors.New("store error"))

				return storage, sessionStorage, generator
			},
			expectedSessionID: "0",
			expectedError:     "StoreSession",
		},
		{
			name:   "new_session_error_invalid_user_id",
			userID: "",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				return storage, sessionStorage, generator
			},
			expectedSessionID: "",
			expectedError:     "NewSession",
		},
		{
			name:   "new_session_error_empty_topics",
			userID: "1",
			topics: []string{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				return storage, sessionStorage, generator
			},
			expectedSessionID: "",
			expectedError:     "NewSession",
		},
		{
			name:   "set_questions_error",
			userID: "1",
			topics: []string{"Go"},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				generator.EXPECT().GenerateID().Return("123")
				sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
					[]string{"Go"}, 1).Return(false, nil)

				storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
					[]entities.Question{}, nil)

				return storage, sessionStorage, generator
			},
			expectedSessionID: "",
			expectedError:     "SetQuestions",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			storage, sessionStorage, generator := tc.setupMocks()

			service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
			require.NoError(t, err)

			ctx := context.Background()
			sessionID, questions, err := service.CreateSession(ctx, tc.userID, tc.topics, 1)

			if tc.expectedError != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectedError)
				require.Equal(t, "", sessionID)
				require.Nil(t, questions)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expectedSessionID, sessionID)
				require.NotNil(t, questions)
				require.Len(t, questions, 1)
			}
		})
	}
}

func TestSessionServiceBase_CompleteSession(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testCases := []struct {
		name       string
		sessionID  string
		answers    []*entities.UserAnswer
		setupMocks func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
			*entitiesTestdata.MockIDGenerator)
		expectedResult *entities.SessionResult
		expectedError  string
	}{
		{
			name:      "success",
			sessionID: "123",
			answers:   []*entities.UserAnswer{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				mockState := entitiesTestdata.NewMockSessionState(ctrl)
				session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

				expectedResult := &entities.SessionResult{
					Status: entities.StatusPassed,
					Score:  100,
				}

				storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session,
					nil)
				mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(nil)
				mockState.EXPECT().GetSessionResult().Return(expectedResult, nil)
				storage.EXPECT().StoreSession(gomock.Any(), session).Return(nil)

				return storage, sessionStorage, generator
			},
			expectedResult: &entities.SessionResult{
				Status: entities.StatusPassed,
				Score:  100,
				UserID: "1",
				Topics: []string{"Go"},
			},
			expectedError: "",
		},
		{
			name:      "session_not_found",
			sessionID: "999",
			answers:   []*entities.UserAnswer{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				storage.EXPECT().GetSessionBySessionID(gomock.Any(), "999").Return(nil,
					errors.New("session not found"))

				return storage, sessionStorage, generator
			},
			expectedResult: nil,
			expectedError:  "GetSessionBySessionID",
		},
		{
			name:      "get_session_result_error",
			sessionID: "123",
			answers:   []*entities.UserAnswer{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				mockState := entitiesTestdata.NewMockSessionState(ctrl)
				session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

				storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session,
					nil)
				mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(nil)
				mockState.EXPECT().GetSessionResult().Return(nil,
					errors.New("session not completed"))

				return storage, sessionStorage, generator
			},
			expectedResult: nil,
			expectedError:  "GetSessionResult",
		},
		{
			name:      "store_session_error",
			sessionID: "123",
			answers:   []*entities.UserAnswer{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				mockState := entitiesTestdata.NewMockSessionState(ctrl)
				session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)
				expectedResult := &entities.SessionResult{
					Status: entities.StatusPassed,
					Score:  100,
				}

				storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session,
					nil)
				mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(nil)
				mockState.EXPECT().GetSessionResult().Return(expectedResult, nil)
				storage.EXPECT().StoreSession(gomock.Any(), session).Return(
					errors.New("store error"))

				return storage, sessionStorage, generator
			},
			expectedResult: nil,
			expectedError:  "StoreSession",
		},
		{
			name:      "set_user_answer_error",
			sessionID: "123",
			answers:   []*entities.UserAnswer{},
			setupMocks: func() (*testdata.MockStorage, *entitiesTestdata.MockSessionStorage,
				*entitiesTestdata.MockIDGenerator) {
				storage := testdata.NewMockStorage(ctrl)
				sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
				generator := entitiesTestdata.NewMockIDGenerator(ctrl)

				mockState := entitiesTestdata.NewMockSessionState(ctrl)
				session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

				storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session,
					nil)
				mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(
					errors.New("invalid answers"))

				return storage, sessionStorage, generator
			},
			expectedResult: nil,
			expectedError:  "SetUserAnswer",
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			storage, sessionStorage, generator := tc.setupMocks()

			service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
			require.NoError(t, err)

			ctx := context.Background()
			result, err := service.CompleteSession(ctx, tc.sessionID, "1", tc.answers)

			if tc.expectedError != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.expectedError)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.expectedResult, result)
			}
		})
	}
}

func TestSessionServiceBase_CompleteSession_ForbiddenForAnotherUser(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	mockState := entitiesTestdata.NewMockSessionState(ctrl)
	session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

	storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session, nil)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	result, err := service.CompleteSession(context.Background(), "123", "2", []*entities.UserAnswer{})

	require.ErrorIs(t, err, entities.ErrForbidden)
	require.Nil(t, result)
}

// QHA «Обрабатываемая ошибка содержимого»: «Тема без вопросов» — пустой набор
// вопросов даёт ErrUnprocessableEntity, StoreSession не вызывается.
func TestSessionServiceBase_CreateSession_TopicWithoutQuestions(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	generator.EXPECT().GenerateID().Return("123")
	sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
		[]string{"Go"}, 1).Return(false, nil)
	storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
		[]entities.Question{}, nil)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	sessionID, questions, err := service.CreateSession(context.Background(), "1",
		[]string{"Go"}, 1)

	require.ErrorIs(t, err, entities.ErrUnprocessableEntity)
	require.Equal(t, "", sessionID)
	require.Nil(t, questions)
}

// QHA «Обрабатываемая ошибка содержимого»: «Вопросы есть не по всем темам» —
// вопросы есть хотя бы по одной теме, сессия создаётся.
func TestSessionServiceBase_CreateSession_QuestionsOnlyForOneTopic(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	generator.EXPECT().GenerateID().Return("123")
	sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
		[]string{"Go", "Databases"}, 1).Return(false, nil)

	mockQuestion := entitiesTestdata.NewMockQuestion(ctrl)
	mockQuestion.EXPECT().ID().Return("q-1").AnyTimes()
	storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go", "Databases"}).Return(
		[]entities.Question{mockQuestion}, nil)
	storage.EXPECT().StoreSession(gomock.Any(), gomock.Any()).Return(nil)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	sessionID, questions, err := service.CreateSession(context.Background(), "1",
		[]string{"Go", "Databases"}, 1)

	require.NoError(t, err)
	require.Equal(t, "123", sessionID)
	require.Len(t, questions, 1)
}

// QHA «Повторное завершение сессии»: «Чужая завершённая сессия» — владелец
// проверяется до состояния, завершённая сессия другого пользователя даёт
// ErrForbidden, сессия не изменяется (StoreSession не вызывается).
func TestSessionServiceBase_CompleteSession_CompletedSessionOfAnotherUser(t *testing.T) {
	t.Parallel()

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	question, err := (&entities.QuestionFactory{}).NewQuestion("q-1",
		entities.SingleSelection, "go-basics", "What is GOROOT?",
		[]string{"variant-1", "variant-2"}, []string{"variant-1"})
	require.NoError(t, err)

	answer, err := entities.NewUserAnswer("q-1", []string{"variant-1"})
	require.NoError(t, err)

	state := entities.NewCompletedSessionState(
		map[string]entities.Question{"q-1": question}, nil,
		[]*entities.UserAnswer{answer}, time.Now().UTC().Add(-time.Hour), false)
	session := entities.NewSessionWithCustomState("sess-1", "owner-1",
		[]string{"go-basics"}, state)

	storage.EXPECT().GetSessionBySessionID(gomock.Any(), "sess-1").Return(session, nil)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	result, err := service.CompleteSession(context.Background(), "sess-1", "intruder-2",
		[]*entities.UserAnswer{})

	require.ErrorIs(t, err, entities.ErrForbidden)
	require.Nil(t, result)
}

func TestSessionServiceBase_GetPassedStudentsTopics(t *testing.T) {
	type stages struct {
		GetPassedTopicsSettings func(ctx context.Context, t *testing.T, storage *testdata.MockStorage, students []string, passedTopics map[string][]*entities.Topic, err error)
		GetPassedTopicsErr      error
	}

	tests := []struct {
		name    string
		stages  stages
		wantErr bool
		resErr  error
	}{
		{
			name: "1",
			stages: stages{
				GetPassedTopicsSettings: setGetPassedTopics,
				GetPassedTopicsErr:      ErrTest,
			},
			wantErr: true,
			resErr:  ErrTest,
		},
		{
			name: "2",
			stages: stages{
				GetPassedTopicsSettings: setGetPassedTopics,
			},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(tb *testing.T) {
			tb.Parallel()

			ctrl := gomock.NewController(tb)
			tb.Cleanup(func() {
				ctrl.Finish()
			})

			storage := testdata.NewMockStorage(ctrl)
			sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
			generator := entitiesTestdata.NewMockIDGenerator(ctrl)

			ctx := context.Background()
			student1 := uuid.NewString()
			student2 := uuid.NewString()
			students := []string{student1, student2}

			topic1 := &entities.Topic{
				ID:    1,
				Title: uuid.NewString(),
			}

			topic2 := &entities.Topic{
				ID:    2,
				Title: uuid.NewString(),
			}

			expectedMap := map[string][]*entities.Topic{
				student1: {topic1, topic2},
				student2: {topic2},
			}

			if tc.stages.GetPassedTopicsSettings != nil {
				if tc.stages.GetPassedTopicsErr != nil {
					expectedMap = nil
				}
				tc.stages.GetPassedTopicsSettings(ctx, tb, storage, students, expectedMap, tc.stages.GetPassedTopicsErr)
			}

			service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
			require.NoError(t, err)

			result, err := service.GetPassedStudentsTopics(ctx, students)
			if tc.wantErr {
				require.ErrorIs(tb, err, tc.resErr)
				require.Nil(tb, result)
				return
			}
			require.NoError(tb, err)
			require.Equal(tb, expectedMap, result)
		})
	}
}

func setGetPassedTopics(ctx context.Context, t *testing.T, storage *testdata.MockStorage, students []string, passedTopics map[string][]*entities.Topic, err error) {
	t.Helper()

	storage.EXPECT().GetPassedUserTopics(ctx, students).Return(passedTopics, err)
}

// captureHandler собирает записи slog для проверки текста журнала.
type captureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureHandler) errorMessages() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	msgs := make([]string, 0, len(h.records))
	for _, r := range h.records {
		if r.Level >= slog.LevelError {
			msgs = append(msgs, r.Message)
		}
	}
	return msgs
}

// Подмена логгера — только в непараллельном тесте: параллельные тести
// пакета продолжены после завершения последовательных.
func setLogCapture(t *testing.T) *captureHandler {
	t.Helper()

	h := &captureHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return h
}

// 50a.1: ошибка SetQuestions фиксируется в span, как в остальных ветках
// CreateSession.
func TestSessionServiceBase_CreateSession_SetQuestionsErrorSpan(t *testing.T) {
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	generator.EXPECT().GenerateID().Return("123")
	sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
		[]string{"Go"}, 1).Return(false, nil)
	storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
		[]entities.Question{}, nil)

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	recorder := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(recorder))
	ctx, span := tp.Tracer("test").Start(context.Background(), "CreateSessionTestSpan")

	_, _, err = service.CreateSession(ctx, "1", []string{"Go"}, 1)
	span.End()

	require.ErrorIs(t, err, entities.ErrUnprocessableEntity)

	spans := recorder.GetSpans()
	require.Len(t, spans, 1)
	require.Equal(t, codes.Error, spans[0].Status.Code)
	require.Contains(t, spans[0].Status.Description,
		"questions for selected topics not changed")
}

// 50a.1: текст журнала соответствует операции — StoreSession, не SetQuestions.
func TestSessionServiceBase_CreateSession_StoreSessionErrorLog(t *testing.T) {
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	generator.EXPECT().GenerateID().Return("123")
	sessionStorage.EXPECT().IsDailySessionLimitReached(gomock.Any(), "1",
		[]string{"Go"}, 1).Return(false, nil)
	mockQuestion := entitiesTestdata.NewMockQuestion(ctrl)
	mockQuestion.EXPECT().ID().Return("1").AnyTimes()
	storage.EXPECT().GetQuestions(gomock.Any(), []string{"Go"}).Return(
		[]entities.Question{mockQuestion}, nil)
	storage.EXPECT().StoreSession(gomock.Any(), gomock.Any()).Return(
		errors.New("store error"))

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	logs := setLogCapture(t)

	_, _, err = service.CreateSession(context.Background(), "1", []string{"Go"}, 1)
	require.Error(t, err)

	require.Equal(t, []string{"StoreSession"}, logs.errorMessages())
}

// 50a.1: текст журнала соответствует операции — SetUserAnswer,
// не GetSessionBySessionID.
func TestSessionServiceBase_CompleteSession_SetUserAnswerErrorLog(t *testing.T) {
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	mockState := entitiesTestdata.NewMockSessionState(ctrl)
	session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

	storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session, nil)
	mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(
		errors.New("invalid answers"))

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	logs := setLogCapture(t)

	result, err := service.CompleteSession(context.Background(), "123", "1",
		[]*entities.UserAnswer{})
	require.Error(t, err)
	require.Nil(t, result)

	require.Equal(t, []string{"SetUserAnswer"}, logs.errorMessages())
}

// 50a.26: текст журнала соответствует операции — StoreSession,
// не GetSessionResult.
func TestSessionServiceBase_CompleteSession_StoreSessionErrorLog(t *testing.T) {
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)

	storage := testdata.NewMockStorage(ctrl)
	sessionStorage := entitiesTestdata.NewMockSessionStorage(ctrl)
	generator := entitiesTestdata.NewMockIDGenerator(ctrl)

	mockState := entitiesTestdata.NewMockSessionState(ctrl)
	session := entities.NewSessionWithCustomState("123", "1", []string{"Go"}, mockState)

	storage.EXPECT().GetSessionBySessionID(gomock.Any(), "123").Return(session, nil)
	mockState.EXPECT().SetUserAnswer([]*entities.UserAnswer{}).Return(nil)
	mockState.EXPECT().GetSessionResult().Return(&entities.SessionResult{
		Status: entities.StatusPassed,
		Score:  100,
	}, nil)
	storage.EXPECT().StoreSession(gomock.Any(), session).Return(
		errors.New("store error"))

	service, err := cases.NewSessionServiceBase(storage, sessionStorage, generator)
	require.NoError(t, err)

	logs := setLogCapture(t)

	result, err := service.CompleteSession(context.Background(), "123", "1",
		[]*entities.UserAnswer{})
	require.Error(t, err)
	require.Nil(t, result)

	require.Equal(t, []string{"StoreSession"}, logs.errorMessages())
}
