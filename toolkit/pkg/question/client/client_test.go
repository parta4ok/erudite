package client_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/parta4ok/kvs/toolkit/pkg/question/client"
	"github.com/stretchr/testify/require"
)

// QHA «Идентификаторы студентов в запросе пройденных тем»: клиент шлёт список
// идентификаторов под ключом student_ids.
func TestClient_GetPassedStudentsTopics_StudentIDsKey(t *testing.T) {
	t.Parallel()

	requests := make(chan []byte, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- body

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"students_topics":{"id-1":[{"id":"1","title":"Go"}]}}`))
	}))
	defer srv.Close()

	cl, err := client.New(srv.URL)
	require.NoError(t, err)

	topics, err := cl.GetPassedStudentsTopics(context.Background(),
		[]string{"id-1", "id-2"})
	require.NoError(t, err)

	require.Equal(t, &client.StudentsTopics{
		StudentsTopics: map[string][]client.Topic{
			"id-1": {{ID: "1", Title: "Go"}},
		},
	}, topics)

	var body map[string][]string
	require.NoError(t, json.Unmarshal(<-requests, &body))
	require.Equal(t, map[string][]string{"student_ids": {"id-1", "id-2"}}, body)
}
