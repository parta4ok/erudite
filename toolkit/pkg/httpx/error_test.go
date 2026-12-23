package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

// Тест объявляет свои sentinel-ошибки и таблицу со всеми кодами словаря «код → текст».
var (
	errBadParam   = errors.New("bad param")
	errBadPass    = errors.New("bad password")
	errDeny       = errors.New("deny")
	errMissing    = errors.New("missing")
	errWrongVerb  = errors.New("wrong verb")
	errClash      = errors.New("clash")
	errIneligible = errors.New("ineligible")
	errCrash      = errors.New("crash")
	errOverload   = errors.New("overload")
)

func testMap() StatusMap {
	return StatusMap{
		{Err: errBadParam, Status: http.StatusBadRequest},
		{Err: errBadPass, Status: http.StatusUnauthorized},
		{Err: errDeny, Status: http.StatusForbidden},
		{Err: errMissing, Status: http.StatusNotFound},
		{Err: errWrongVerb, Status: http.StatusMethodNotAllowed},
		{Err: errClash, Status: http.StatusConflict},
		{Err: errIneligible, Status: http.StatusUnprocessableEntity},
		{Err: errCrash, Status: http.StatusInternalServerError},
		{Err: errOverload, Status: http.StatusServiceUnavailable},
	}
}

// AHA «Единая таблица кодов ответов»: «Код по строке таблицы» — завёрнутая через pkg/errors
// ошибка даёт код строки; err_msg — открытый текст кода без текста обёртки.
func TestError_RowStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		sentinel   error
		wantStatus int
		wantErrMsg string
	}{
		{"400", errBadParam, http.StatusBadRequest, "invalid param"},
		{"401", errBadPass, http.StatusUnauthorized, "unauthorized"},
		{"403", errDeny, http.StatusForbidden, "forbidden"},
		{"404", errMissing, http.StatusNotFound, "not found"},
		{"405", errWrongVerb, http.StatusMethodNotAllowed, "method not allowed"},
		{"409", errClash, http.StatusConflict, "conflict"},
		{"422", errIneligible, http.StatusUnprocessableEntity, "unprocessable entity"},
		{"500", errCrash, http.StatusInternalServerError, "internal error"},
		{"503", errOverload, http.StatusServiceUnavailable, "service unavailable"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			err := errors.Wrap(tc.sentinel, "wrapper context")
			rec := httptest.NewRecorder()

			Error(rec, err, testMap())

			require.Equal(it, tc.wantStatus, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it,
				`{"status_code":`+strconv.Itoa(tc.wantStatus)+`,"err_msg":"`+tc.wantErrMsg+`"}`,
				rec.Body.String())
			require.NotContains(it, rec.Body.String(), "wrapper context")
		})
	}
}

// AHA «Единая таблица кодов ответов»: ошибка, совпадающая с двумя строками, — берётся первая строка.
func TestError_FirstMatchingRow(t *testing.T) {
	t.Parallel()

	errParent := errors.New("parent")
	errChild := errors.Wrap(errParent, "child") // errors.Is истинен для обеих строк
	m := StatusMap{
		{Err: errChild, Status: http.StatusBadRequest},
		{Err: errParent, Status: http.StatusConflict},
	}

	rec := httptest.NewRecorder()
	Error(rec, errChild, m)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.JSONEq(t, `{"status_code":400,"err_msg":"invalid param"}`, rec.Body.String())
}

// AHA «Единая таблица кодов ответов»: «Ошибка вне таблицы» — 500, internal error, без текста внутренней ошибки.
func TestError_OutsideTable(t *testing.T) {
	t.Parallel()

	t.Run("unmapped error", func(it *testing.T) {
		it.Parallel()

		rec := httptest.NewRecorder()
		Error(rec, errors.Wrap(errors.New("db down"), "storage failure"), testMap())

		require.Equal(it, http.StatusInternalServerError, rec.Code)
		require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
		require.JSONEq(it, `{"status_code":500,"err_msg":"internal error"}`, rec.Body.String())
		require.NotContains(it, rec.Body.String(), "db down")
	})

	t.Run("empty table", func(it *testing.T) {
		it.Parallel()

		rec := httptest.NewRecorder()
		Error(rec, errors.New("db down"), nil)

		require.Equal(it, http.StatusInternalServerError, rec.Code)
		require.JSONEq(it, `{"status_code":500,"err_msg":"internal error"}`, rec.Body.String())
	})
}

// Словарь «код → текст»: WriteStatus пишет тело с открытым текстом кода.
func TestWriteStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, "invalid param"},
		{http.StatusUnauthorized, "unauthorized"},
		{http.StatusForbidden, "forbidden"},
		{http.StatusNotFound, "not found"},
		{http.StatusMethodNotAllowed, "method not allowed"},
		{http.StatusConflict, "conflict"},
		{http.StatusUnprocessableEntity, "unprocessable entity"},
		{http.StatusInternalServerError, "internal error"},
		{http.StatusServiceUnavailable, "service unavailable"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(strconv.Itoa(tc.status), func(it *testing.T) {
			it.Parallel()

			rec := httptest.NewRecorder()
			WriteStatus(rec, tc.status)

			require.Equal(it, tc.status, rec.Code)
			require.Equal(it, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(it,
				`{"status_code":`+strconv.Itoa(tc.status)+`,"err_msg":"`+tc.want+`"}`,
				rec.Body.String())
		})
	}
}

// AHA «Единообразное тело ошибки»: «Пустой текст ошибки» — ключ err_msg присутствует с пустым значением.
func TestWriteError_EmptyMessage(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	WriteError(rec, http.StatusBadRequest, "")

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Contains(t, body, "err_msg")
	require.Empty(t, body["err_msg"])
	require.EqualValues(t, http.StatusBadRequest, body["status_code"])
}
