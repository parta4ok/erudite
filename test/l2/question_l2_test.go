//go:build KVS_TEST_L2

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	baseURL = "http://localhost:8080/kvs/v1"
	timeout = 30 * time.Second
)

const (
	rootUserID = "1"
)

func Test_Topics_Success(t *testing.T) {
	t.Parallel()

	token := getJwt(t)
	require.NotEqual(t, "", token)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/topics", nil)
	require.NoError(t, err)

	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", token))

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var response struct {
		Topics []string `json:"topics"`
	}
	err = json.Unmarshal(body, &response)
	require.NoError(t, err)

	require.Greater(t, len(response.Topics), 0)
}

func Test_Topics_Unauthorized(t *testing.T) {
	t.Parallel()

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/topics", nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	var errBody struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(body, &errBody))
	require.Equal(t, http.StatusUnauthorized, errBody.StatusCode)
	require.NotEmpty(t, errBody.ErrMsg)
}

func TestCreateSession(t *testing.T) {
	t.Parallel()

	_ = rootUserID

	requestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	jsonBody, err := json.Marshal(requestBody)
	require.NoError(t, err)

	token := getJwt(t)
	require.NotEqual(t, "", token)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/start_session", baseURL), bytes.NewBuffer(jsonBody))
	require.NoError(t, err)

	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", token))

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("Failed to read response body: %v", err)
	}

	var response struct {
		SessionID string        `json:"session_id"`
		Topics    []string      `json:"topics"`
		Questions []interface{} `json:"questions"`
	}
	err = json.Unmarshal(body, &response)
	require.NoError(t, err)

	require.NotEqual(t, response.SessionID, 0)

	require.NotEqual(t, len(response.Questions), 0)
}

func TestCompleteSession(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)

	_, jwt := createUser(t, adminJWT, "Student")

	requestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	jsonBody, err := json.Marshal(requestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	url := fmt.Sprintf("%s/start_session", baseURL)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(body, &sessionResponse)
	require.NoError(t, err)

	require.NotEqual(t, sessionResponse.SessionID, "")

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	jsonBody, err = json.Marshal(completeBody)
	require.NoError(t, err)
	url = fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	req, err = http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err = client.Do(req)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err = io.ReadAll(resp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(body, &resultResponse)
	require.NoError(t, err)

	require.NotEmpty(t, resultResponse.Grade)
}

func TestCompleteSessionTwiceFailure(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	_, jwt := createUser(t, adminJWT, "Student")

	requestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	jsonBody, err := json.Marshal(requestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	url := fmt.Sprintf("%s/start_session", baseURL)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(body, &sessionResponse)
	require.NoError(t, err)

	require.NotEqual(t, sessionResponse.SessionID, "")

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	jsonBody, err = json.Marshal(completeBody)
	require.NoError(t, err)
	url = fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	req, err = http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err = client.Do(req)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err = io.ReadAll(resp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(body, &resultResponse)
	require.NoError(t, err)

	require.NotEmpty(t, resultResponse.Grade)

	// QHA «Повторное завершение сессии»: повторное завершение завершённой
	// сессии даёт 409 с телом единого envelope, результат сессии прежний.
	repeatReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	require.NoError(t, err)
	repeatReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	repeatReq.Header.Add("Content-Type", "application/json")

	repeatResp, err := client.Do(repeatReq)
	require.NoError(t, err)
	defer repeatResp.Body.Close()

	require.Equal(t, http.StatusConflict, repeatResp.StatusCode)
	require.Equal(t, "application/json", repeatResp.Header.Get("Content-Type"))

	repeatBody, err := io.ReadAll(repeatResp.Body)
	require.NoError(t, err)

	var conflictBody struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(repeatBody, &conflictBody))
	require.Equal(t, http.StatusConflict, conflictBody.StatusCode)
	require.Equal(t, "conflict", conflictBody.ErrMsg)

	sessionsReq, err := http.NewRequest(http.MethodGet, baseURL+"/completed_sessions", nil)
	require.NoError(t, err)
	sessionsReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))

	sessionsResp, err := client.Do(sessionsReq)
	require.NoError(t, err)
	defer sessionsResp.Body.Close()

	require.Equal(t, http.StatusOK, sessionsResp.StatusCode)

	sessionsBody, err := io.ReadAll(sessionsResp.Body)
	require.NoError(t, err)

	var sessionsList struct {
		CompletedSessions []struct {
			SessionResult struct {
				IsSuccess bool   `json:"is_success"`
				Grade     string `json:"grade"`
			} `json:"session_result"`
		} `json:"completed_sessions"`
	}
	require.NoError(t, json.Unmarshal(sessionsBody, &sessionsList))
	require.Len(t, sessionsList.CompletedSessions, 1)
	require.Equal(t, resultResponse.IsSuccess,
		sessionsList.CompletedSessions[0].SessionResult.IsSuccess)
	require.Equal(t, resultResponse.Grade,
		sessionsList.CompletedSessions[0].SessionResult.Grade)

	requestBody = map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	jsonBody, err = json.Marshal(requestBody)
	require.NoError(t, err)

	url = fmt.Sprintf("%s/start_session", baseURL)
	req, err = http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err = client.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

// QHA «Обрабатываемая ошибка содержимого»: ответ без question_id даёт 422,
// сессия остаётся активной и завершается повторным корректным запросом.
func TestCompleteSession_AnswerWithoutQuestionID(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	_, jwt := createUser(t, adminJWT, "Student")

	requestBody := map[string]interface{}{
		"topics": []string{"Базы данных"},
	}
	jsonBody, err := json.Marshal(requestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/start_session", bytes.NewReader(jsonBody))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&sessionResponse))
	require.NotEmpty(t, sessionResponse.SessionID)

	brokenBody := `{"user_answers":[{"answers":["variant-1"]}]}`
	brokenReq, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID),
		strings.NewReader(brokenBody))
	require.NoError(t, err)
	brokenReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	brokenReq.Header.Add("Content-Type", "application/json")

	brokenResp, err := client.Do(brokenReq)
	require.NoError(t, err)
	defer brokenResp.Body.Close()

	require.Equal(t, http.StatusUnprocessableEntity, brokenResp.StatusCode)

	brokenRespBody, err := io.ReadAll(brokenResp.Body)
	require.NoError(t, err)

	var errBody struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(brokenRespBody, &errBody))
	require.Equal(t, http.StatusUnprocessableEntity, errBody.StatusCode)
	require.Equal(t, "unprocessable entity", errBody.ErrMsg)

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeJSON, err := json.Marshal(UserAnswersListDTO{AnswersList: answers})
	require.NoError(t, err)

	completeReq, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID),
		bytes.NewReader(completeJSON))
	require.NoError(t, err)
	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode)
}

func TestUserDeletion(t *testing.T) {
	adminJWT := getJwt(t)
	userID, _ := createUser(t, adminJWT, "Student")

	deleteUser(t, adminJWT, userID)
}

func TestErrorCases(t *testing.T) {
	client := &http.Client{Timeout: timeout}

	jwt := getJwt(t)
	t.Run("NonExistentTopics", func(t *testing.T) {
		requestBody := map[string]interface{}{
			"topics": []string{"not existning topic"},
		}
		jsonBody, err := json.Marshal(requestBody)
		require.NoError(t, err)

		_, studentJWT := createUser(t, jwt, "Student")

		url := fmt.Sprintf("%s/start_session", baseURL)
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
		require.NoError(t, err)
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
		req.Header.Add("Content-Type", "application/json")

		resp, err := client.Do(req)
		require.NoError(t, err)

		defer func() {
			err = resp.Body.Close()
			require.NoError(t, err)
		}()

		require.Equal(t, http.StatusNotFound, resp.StatusCode)
	})

	t.Run("InvalidRequestFormat", func(t *testing.T) {
		invalidJSON := `{"topics": "not an array"}`

		_, studentJWT := createUser(t, jwt, "Student")
		url := fmt.Sprintf("%s/start_session", baseURL)
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader([]byte(invalidJSON)))
		require.NoError(t, err)
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
		req.Header.Add("Content-Type", "application/json")

		resp, err := client.Do(req)
		require.NoError(t, err)

		defer func() {
			err = resp.Body.Close()
			require.NoError(t, err)
		}()

		require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("NonExistentSession", func(t *testing.T) {
		requestBody := map[string]interface{}{
			"user_answer": []map[string]interface{}{
				{
					"question_id": 1,
					"answers":     []string{"test"},
				},
			},
		}
		jsonBody, err := json.Marshal(requestBody)
		require.NoError(t, err)
		_, studentJWT := createUser(t, jwt, "Student")
		sessionID := fmt.Sprintf("%d", time.Now().UnixMilli())

		url := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionID)
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader([]byte(jsonBody)))
		require.NoError(t, err)
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
		req.Header.Add("Content-Type", "application/json")

		resp, err := client.Do(req)
		require.NoError(t, err)

		defer func() {
			err = resp.Body.Close()
			require.NoError(t, err)
		}()
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
}

func TestConcurrentRequests(t *testing.T) {
	client := &http.Client{Timeout: timeout}
	jwt := getJwt(t)

	t.Run("ConcurrentTopicsRequests", func(t *testing.T) {
		const numRequests = 10
		results := make(chan error, numRequests)

		for i := 0; i < numRequests; i++ {
			go func() {
				req, err := http.NewRequest(http.MethodGet, baseURL+"/topics", nil)
				require.NoError(t, err)
				req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
				req.Header.Add("Content-Type", "application/json")

				resp, err := client.Do(req)
				require.NoError(t, err)
				if err != nil {
					results <- err
					return
				}
				defer func() {
					err = resp.Body.Close()
					require.NoError(t, err)
				}()

				if resp.StatusCode != http.StatusOK {
					results <- fmt.Errorf("unexpected status code: %d", resp.StatusCode)
					return
				}

				results <- nil
			}()
		}

		for i := 0; i < numRequests; i++ {
			err := <-results
			require.NoError(t, err)
		}
	})
}

func TestUpdateUser(t *testing.T) {
	rootAdminJWT := getJwt(t)
	adminUserID, adminJWT := createUser(t, rootAdminJWT, "Admin")

	t.Run("AdminCanCreateUser", func(t *testing.T) {
		testUserID, _ := createUser(t, adminJWT, "Student")
		deleteUser(t, adminJWT, testUserID)
	})

	t.Run("AdminCanDeleteUser", func(t *testing.T) {
		testUserID, _ := createUser(t, rootAdminJWT, "Student")
		deleteUser(t, adminJWT, testUserID)
	})

	newLogin := "updated_student_" + uuid.New().String()
	newPassword := "new_student_password"
	updateUserToStudentWithCredentials(t, rootAdminJWT, adminUserID, newLogin, newPassword)
	studentJWT := getNewUserJwt(t, newLogin, newPassword)
	t.Run("StudentCannotCreateUser", func(t *testing.T) {
		client := &http.Client{Timeout: timeout}

		bodyDTO := &UserDTO{
			Username: "test_user_" + uuid.New().String(),
			Password: "test_password",
			Rights:   []string{"student"},
			Contacts: map[string]string{"email": "test@test.com"},
		}

		data, err := json.Marshal(&bodyDTO)
		require.NoError(t, err)

		req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
		require.NoError(t, err)
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
		req.Header.Add("Content-Type", "application/json")

		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, http.StatusForbidden, resp.StatusCode)
	})

	t.Run("StudentCannotDeleteUser", func(t *testing.T) {
		client := &http.Client{Timeout: timeout}

		testUserID, _ := createUser(t, rootAdminJWT, "Student")

		req, err := http.NewRequest(http.MethodDelete, "http://localhost:8090/auth/v1/delete-user/"+testUserID, nil)
		require.NoError(t, err)
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
		req.Header.Add("Content-Type", "application/json")

		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, http.StatusForbidden, resp.StatusCode)

		deleteUser(t, rootAdminJWT, testUserID)
	})

	deleteUser(t, rootAdminJWT, adminUserID)
}

type UserAnswerDTO struct {
	QuestionID string   `json:"question_id"`
	Answers    []string `json:"answers"`
}

type UserAnswersListDTO struct {
	AnswersList []UserAnswerDTO `json:"user_answers"`
}

func getJwt(t *testing.T) string {
	t.Helper()

	client := &http.Client{Timeout: timeout}
	type AuthData struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	data, err := json.Marshal(&AuthData{Username: "admin@kvs.ru", Password: "password123"})
	require.NoError(t, err)

	resp, err := client.Post("http://localhost:8090/auth/v1/signin", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	type Token struct {
		Token string `json:"token"`
	}

	var token Token

	err = json.NewDecoder(resp.Body).Decode(&token)
	require.NoError(t, err)

	return token.Token
}

func getNewUserJwt(t *testing.T, login, pass string) string {
	t.Helper()

	client := &http.Client{Timeout: timeout}
	type AuthData struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	data, err := json.Marshal(&AuthData{Username: login, Password: pass})
	require.NoError(t, err)

	resp, err := client.Post("http://localhost:8090/auth/v1/signin", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	defer resp.Body.Close()

	type Token struct {
		Token string `json:"token"`
	}

	var token Token

	err = json.NewDecoder(resp.Body).Decode(&token)
	require.NoError(t, err)

	return token.Token
}

func createUser(t *testing.T, adminJWT string, userStatus string) (string, string) {
	t.Helper()

	var rights []string
	switch userStatus {
	case "Admin":
		rights = []string{"admin", "unlimited_sessions"}
	case "Mentor":
		rights = []string{"mentor", "get_report", "unlimited_sessions"}
	default:
		rights = []string{"student"}
	}

	bodyDTO := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   rights,
		Contacts: map[string]string{"phone": uuid.NewString(), "telegram": uuid.NewString()},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}()

	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		// required: true
		UserID string `json:"user_id"`
	}

	var AddUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&AddUserRespDTO)
	require.NoError(t, err)

	require.NotEqual(t, "", AddUserRespDTO.UserID)

	return AddUserRespDTO.UserID, getNewUserJwt(t, bodyDTO.Username, bodyDTO.Password)
}

func deleteUser(t *testing.T, adminJWT string, userID string) {
	t.Helper()

	client := &http.Client{Timeout: timeout}

	req, err := http.NewRequest(http.MethodDelete, "http://localhost:8090/auth/v1/delete-user/"+userID, nil)
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)

	defer func() {
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}()

	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func updateUserToStudentWithCredentials(t *testing.T, adminJWT string, userID string, newLogin string, newPassword string) {
	t.Helper()

	updateDTO := &UserDTO{
		Username: newLogin,
		Password: newPassword,
		Rights:   []string{"student"},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&updateDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPatch, "http://localhost:8090/auth/v1/update-user/"+userID, bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestCompleteStudentWorkflowWithLinkedID(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createMentorWithEmail(t, adminJWT, "nvmaslenko@yandex.ru")
	require.NotEmpty(t, mentorID)
	require.NotEmpty(t, mentorJWT)

	groupID := createGroup(t, adminJWT, "Test Group Email"+uuid.NewString(), mentorID)
	require.NotEmpty(t, groupID)

	studentID, studentJWT := createStudentWithGroup(t, adminJWT, groupID)
	require.NotEmpty(t, studentID)
	require.NotEmpty(t, studentJWT)

	sessionRequestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	sessionJSON, err := json.Marshal(sessionRequestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	sessionURL := fmt.Sprintf("%s/start_session", baseURL)
	sessionReq, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)

	sessionReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	sessionReq.Header.Add("Content-Type", "application/json")

	sessionResp, err := client.Do(sessionReq)
	require.NoError(t, err)
	defer sessionResp.Body.Close()

	require.Equal(t, http.StatusCreated, sessionResp.StatusCode)

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	sessionBody, err := io.ReadAll(sessionResp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(sessionBody, &sessionResponse)
	require.NoError(t, err)

	require.NotEmpty(t, sessionResponse.SessionID)
	require.Greater(t, len(sessionResponse.Questions), 0)
	require.Equal(t, 2, len(sessionResponse.Topics))

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	completeJSON, err := json.Marshal(completeBody)
	require.NoError(t, err)

	completeURL := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	completeReq, err := http.NewRequest(http.MethodPost, completeURL, bytes.NewReader(completeJSON))
	require.NoError(t, err)

	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode)

	completeBodyResult, err := io.ReadAll(completeResp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(completeBodyResult, &resultResponse)
	require.NoError(t, err)

	require.NotEmpty(t, resultResponse.Grade)
}

func createGroup(t *testing.T, adminJWT string, title string, mentorID string) string {
	t.Helper()

	type AddGroupRequestDTO struct {
		Title    string `json:"title"`
		MentorID string `json:"mentor_id"`
	}

	groupDTO := &AddGroupRequestDTO{
		Title:    title,
		MentorID: mentorID,
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(groupDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-group", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddGroupResponseDTO struct {
		GroupID string `json:"group_id"`
	}

	var addGroupRespDTO AddGroupResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addGroupRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addGroupRespDTO.GroupID)

	return addGroupRespDTO.GroupID
}

func createStudentWithGroup(t *testing.T, adminJWT string, groupID string) (string, string) {
	t.Helper()

	rights := []string{"student"}

	studentUsername := uuid.NewString()
	studentPassword := uuid.NewString()
	studentFullName := "Student " + uuid.NewString()

	bodyDTO := &UserDTO{
		Username: studentUsername,
		Password: studentPassword,
		FullName: studentFullName,
		Rights:   rights,
		Contacts: map[string]string{
			"email":    studentUsername + "@student.test.com",
			"phone":    uuid.NewString(),
			"telegram": uuid.NewString(),
		},
		GroupID: groupID,
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	studentJWT := getNewUserJwt(t, studentUsername, studentPassword)

	return addUserRespDTO.UserID, studentJWT
}

func createMentorWithEmail(t *testing.T, adminJWT string, email string) (string, string) {
	t.Helper()

	rights := []string{"mentor", "get_report", "unlimited_sessions"}

	mentorUsername := uuid.NewString()
	mentorPassword := uuid.NewString()
	mentorFullName := uuid.NewString()

	bodyDTO := &UserDTO{
		Username: mentorUsername,
		Password: mentorPassword,
		FullName: mentorFullName,
		Rights:   rights,
		Contacts: map[string]string{
			"email":    email,
			"phone":    uuid.NewString(),
			"telegram": uuid.NewString(),
		},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	mentorJWT := getNewUserJwt(t, mentorUsername, mentorPassword)

	return addUserRespDTO.UserID, mentorJWT
}

func TestCompleteStudentWorkflowWithTelegramLinkedID(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createMentorWithTelegram(t, adminJWT, "164718531")
	require.NotEmpty(t, mentorID)
	require.NotEmpty(t, mentorJWT)

	groupID := createGroup(t, adminJWT, "Test Group Telegram_"+uuid.NewString(), mentorID)
	require.NotEmpty(t, groupID)

	studentID, studentJWT := createStudentWithGroup(t, adminJWT, groupID)
	require.NotEmpty(t, studentID)
	require.NotEmpty(t, studentJWT)

	sessionRequestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	sessionJSON, err := json.Marshal(sessionRequestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	sessionURL := fmt.Sprintf("%s/start_session", baseURL)
	sessionReq, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)

	sessionReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	sessionReq.Header.Add("Content-Type", "application/json")

	sessionResp, err := client.Do(sessionReq)
	require.NoError(t, err)
	defer sessionResp.Body.Close()

	require.Equal(t, http.StatusCreated, sessionResp.StatusCode)

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	sessionBody, err := io.ReadAll(sessionResp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(sessionBody, &sessionResponse)
	require.NoError(t, err)

	require.NotEmpty(t, sessionResponse.SessionID)
	require.Greater(t, len(sessionResponse.Questions), 0)
	require.Equal(t, 2, len(sessionResponse.Topics))

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	completeJSON, err := json.Marshal(completeBody)
	require.NoError(t, err)

	completeURL := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	completeReq, err := http.NewRequest(http.MethodPost, completeURL, bytes.NewReader(completeJSON))
	require.NoError(t, err)

	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode)

	completeBodyResult, err := io.ReadAll(completeResp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(completeBodyResult, &resultResponse)
	require.NoError(t, err)

	require.NotEmpty(t, resultResponse.Grade)
}

func createMentorWithTelegram(t *testing.T, adminJWT string, telegramID string) (string, string) {
	t.Helper()

	rights := []string{"mentor", "get_report", "unlimited_sessions"}

	mentorUsername := uuid.NewString()
	mentorPassword := uuid.NewString()
	mentorFullName := uuid.NewString()

	bodyDTO := &UserDTO{
		Username: mentorUsername,
		Password: mentorPassword,
		FullName: mentorFullName,
		Rights:   rights,
		Contacts: map[string]string{
			"telegram": telegramID,
			"phone":    uuid.NewString(),
			"email":    uuid.NewString() + "@test.com",
		},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	mentorJWT := getNewUserJwt(t, mentorUsername, mentorPassword)

	return addUserRespDTO.UserID, mentorJWT
}

type UserDTO struct {
	// required: true
	Username string `json:"username"`
	// required: true
	Password string `json:"password"`
	// required: true
	FullName string `json:"fullname"`
	// required: true
	Rights   []string          `json:"rights"`
	Contacts map[string]string `json:"contacts,omitempty"`
	GroupID  string            `json:"group_id,omitempty"`
}

func TestCompleteSessionWithExpiredTime(t *testing.T) {
	t.Skip("this test skipped becouse time_to_respond" +
		" in deployment file of question service has value > 1s")
	t.Parallel()

	adminJWT := getJwt(t)

	_, jwt := createUser(t, adminJWT, "Student")

	requestBody := map[string]interface{}{
		"topics": []string{"Базы данных"},
	}

	jsonBody, err := json.Marshal(requestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	url := fmt.Sprintf("%s/start_session", baseURL)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(body, &sessionResponse)
	require.NoError(t, err)

	require.NotEqual(t, sessionResponse.SessionID, "")

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	time.Sleep(11 * time.Second)
	jsonBody, err = json.Marshal(completeBody)
	require.NoError(t, err)
	url = fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	req, err = http.NewRequest(http.MethodPost, url, bytes.NewReader(jsonBody))
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", jwt))
	req.Header.Add("Content-Type", "application/json")

	require.NoError(t, err)

	resp, err = client.Do(req)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err = io.ReadAll(resp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(body, &resultResponse)
	require.NoError(t, err)

	require.Contains(t, resultResponse.Grade, "session expired")
	require.NotEmpty(t, resultResponse.Grade)
}

func TestMentorCanCreateMultipleSessionsPerDay(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createUser(t, adminJWT, "Mentor")
	require.NotEmpty(t, mentorID)
	require.NotEmpty(t, mentorJWT)

	topics := []string{"Базы данных", "Базовые типы в Go"}
	client := &http.Client{Timeout: timeout}

	sessionBody := map[string]interface{}{
		"topics": topics,
	}
	sessionJSON, err := json.Marshal(sessionBody)
	require.NoError(t, err)

	sessionURL := fmt.Sprintf("%s/start_session", baseURL)
	req, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode, "First mentor session should be created successfully")

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(body, &sessionResponse)
	require.NoError(t, err)
	require.NotEmpty(t, sessionResponse.SessionID)

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	completeJSON, err := json.Marshal(completeBody)
	require.NoError(t, err)

	completeURL := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	completeReq, err := http.NewRequest(http.MethodPost, completeURL, bytes.NewReader(completeJSON))
	require.NoError(t, err)
	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode, "First mentor session should be completed successfully")

	secondReq, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)
	secondReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))
	secondReq.Header.Add("Content-Type", "application/json")

	secondResp, err := client.Do(secondReq)
	require.NoError(t, err)
	defer secondResp.Body.Close()

	require.Equal(t, http.StatusCreated, secondResp.StatusCode, "Second mentor session should be created successfully")

	var secondSessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	secondBody, err := io.ReadAll(secondResp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(secondBody, &secondSessionResponse)
	require.NoError(t, err)
	require.NotEmpty(t, secondSessionResponse.SessionID)

	var secondAnswers []UserAnswerDTO
	for _, question := range secondSessionResponse.Questions {
		secondAnswers = append(secondAnswers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	secondCompleteBody := UserAnswersListDTO{
		AnswersList: secondAnswers,
	}

	secondCompleteJSON, err := json.Marshal(secondCompleteBody)
	require.NoError(t, err)

	secondCompleteURL := fmt.Sprintf("%s/%s/complete_session", baseURL, secondSessionResponse.SessionID)
	secondCompleteReq, err := http.NewRequest(http.MethodPost, secondCompleteURL, bytes.NewReader(secondCompleteJSON))
	require.NoError(t, err)
	secondCompleteReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))
	secondCompleteReq.Header.Add("Content-Type", "application/json")

	secondCompleteResp, err := client.Do(secondCompleteReq)
	require.NoError(t, err)
	defer secondCompleteResp.Body.Close()

	require.Equal(t, http.StatusOK, secondCompleteResp.StatusCode, "Second mentor session should be completed successfully")

	deleteUser(t, adminJWT, mentorID)
}

func TestStudentCannotCreateSecondSessionAfterCompletingFirst(t *testing.T) {
	// t.Skip("skipped because depend on day_session_limit parameter from question.yaml")
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	studentID, studentJWT := createUser(t, adminJWT, "Student")
	require.NotEmpty(t, studentID)
	require.NotEmpty(t, studentJWT)

	topics := []string{"Базы данных", "Базовые типы в Go"}
	client := &http.Client{Timeout: timeout}

	sessionBody := map[string]interface{}{
		"topics": topics,
	}
	sessionJSON, err := json.Marshal(sessionBody)
	require.NoError(t, err)

	sessionURL := fmt.Sprintf("%s/start_session", baseURL)
	req, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode, "First student session should be created successfully")

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(body, &sessionResponse)
	require.NoError(t, err)
	require.NotEmpty(t, sessionResponse.SessionID)

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	completeJSON, err := json.Marshal(completeBody)
	require.NoError(t, err)

	completeURL := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	completeReq, err := http.NewRequest(http.MethodPost, completeURL, bytes.NewReader(completeJSON))
	require.NoError(t, err)
	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode, "First student session should be completed successfully")

	completeBodyResult, err := io.ReadAll(completeResp.Body)
	require.NoError(t, err)

	var resultResponse struct {
		IsSuccess bool   `json:"is_success"`
		Grade     string `json:"grade"`
	}
	err = json.Unmarshal(completeBodyResult, &resultResponse)
	require.NoError(t, err)

	require.NotEmpty(t, resultResponse.Grade)

	secondReq, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)
	secondReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	secondReq.Header.Add("Content-Type", "application/json")

	secondResp, err := client.Do(secondReq)
	require.NoError(t, err)
	defer secondResp.Body.Close()

	require.Equal(t, http.StatusForbidden, secondResp.StatusCode, "Second student session should be forbidden after completing first session")

	deleteUser(t, adminJWT, studentID)
}

func createMentorWithReadableName(t *testing.T, adminJWT string, fullName string) (string, string) {
	t.Helper()

	rights := []string{"mentor", "get_report", "unlimited_sessions"}

	mentorUsername := "mentor_" + uuid.NewString()[:8]
	mentorPassword := "password123"

	bodyDTO := &UserDTO{
		Username: mentorUsername,
		Password: mentorPassword,
		FullName: fullName,
		Rights:   rights,
		Contacts: map[string]string{
			"email":    mentorUsername + "@mentor.test.com",
			"phone":    "+7900" + uuid.NewString()[:7],
			"telegram": "@" + mentorUsername,
		},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	mentorJWT := getNewUserJwt(t, mentorUsername, mentorPassword)

	return addUserRespDTO.UserID, mentorJWT
}

func createStudentWithReadableName(t *testing.T, adminJWT string, groupID string, fullName string) (string, string) {
	t.Helper()

	rights := []string{"student"}

	studentUsername := "student_" + uuid.NewString()[:8]
	studentPassword := "password123"

	bodyDTO := &UserDTO{
		Username: studentUsername,
		Password: studentPassword,
		FullName: fullName,
		Rights:   rights,
		Contacts: map[string]string{
			"email":    studentUsername + "@student.test.com",
			"phone":    "+7900" + uuid.NewString()[:7],
			"telegram": "@" + studentUsername,
		},
		GroupID: groupID,
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	studentJWT := getNewUserJwt(t, studentUsername, studentPassword)

	return addUserRespDTO.UserID, studentJWT
}

func Test_GetMentorGroups_Success(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createMentorWithReadableName(t, adminJWT, "Александр Петров")
	require.NotEmpty(t, mentorID)
	require.NotEmpty(t, mentorJWT)

	testSuffix := uuid.NewString()[:8]
	group1ID := createGroup(t, adminJWT, "Группа Backend Разработки "+testSuffix, mentorID)
	require.NotEmpty(t, group1ID)

	group2ID := createGroup(t, adminJWT, "Группа Frontend Разработки "+testSuffix, mentorID)
	require.NotEmpty(t, group2ID)

	student1ID, _ := createStudentWithReadableName(t, adminJWT, group1ID, "Иван Иванов")
	require.NotEmpty(t, student1ID)

	student2ID, _ := createStudentWithReadableName(t, adminJWT, group1ID, "Мария Сидорова")
	require.NotEmpty(t, student2ID)

	student3ID, _ := createStudentWithReadableName(t, adminJWT, group2ID, "Петр Смирнов")
	require.NotEmpty(t, student3ID)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, "http://localhost:8090/auth/v1/mentor-groups", nil)
	require.NoError(t, err)

	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	type StudentDTO struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Fullname string `json:"fullname"`
	}

	type GroupDTO struct {
		ID       string       `json:"id"`
		Name     string       `json:"name"`
		Students []StudentDTO `json:"students"`
	}

	var groups []GroupDTO
	err = json.NewDecoder(resp.Body).Decode(&groups)
	require.NoError(t, err)

	require.Len(t, groups, 2)

	var backendGroup, frontendGroup GroupDTO
	var backendFound, frontendFound bool

	for _, group := range groups {
		if strings.Contains(group.Name, "Backend") {
			backendGroup = group
			backendFound = true
		} else if strings.Contains(group.Name, "Frontend") {
			frontendGroup = group
			frontendFound = true
		}
	}

	require.True(t, backendFound, "Backend group not found")
	require.True(t, frontendFound, "Frontend group not found")
	require.Equal(t, group1ID, backendGroup.ID)
	require.Len(t, backendGroup.Students, 2)

	require.Equal(t, group2ID, frontendGroup.ID)
	require.Len(t, frontendGroup.Students, 1)

	studentsMap := make(map[string]StudentDTO)
	for _, student := range backendGroup.Students {
		studentsMap[student.Fullname] = student
	}
	for _, student := range frontendGroup.Students {
		studentsMap[student.Fullname] = student
	}

	require.Contains(t, studentsMap, "Иван Иванов")
	require.Contains(t, studentsMap, "Мария Сидорова")
	require.Contains(t, studentsMap, "Петр Смирнов")

	require.Equal(t, student1ID, studentsMap["Иван Иванов"].ID)
	require.Equal(t, student2ID, studentsMap["Мария Сидорова"].ID)
	require.Equal(t, student3ID, studentsMap["Петр Смирнов"].ID)

	for _, student := range studentsMap {
		require.NotEmpty(t, student.Username)
	}

	deleteUser(t, adminJWT, student1ID)
	deleteUser(t, adminJWT, student2ID)
	deleteUser(t, adminJWT, student3ID)
	deleteUser(t, adminJWT, mentorID)
}

func TestMentorGetPassedTopicsReport(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createMentorWithReportRights(t, adminJWT, "Ментор Отчетов")
	require.NotEmpty(t, mentorID)
	require.NotEmpty(t, mentorJWT)

	groupID := createGroup(t, adminJWT, "Test Report Group "+uuid.NewString(), mentorID)
	require.NotEmpty(t, groupID)

	studentID, studentJWT := createStudentWithGroup(t, adminJWT, groupID)
	require.NotEmpty(t, studentID)
	require.NotEmpty(t, studentJWT)

	sessionRequestBody := map[string]interface{}{
		"topics": []string{"Базы данных", "Базовые типы в Go"},
	}

	sessionJSON, err := json.Marshal(sessionRequestBody)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	sessionURL := fmt.Sprintf("%s/start_session", baseURL)
	sessionReq, err := http.NewRequest(http.MethodPost, sessionURL, bytes.NewReader(sessionJSON))
	require.NoError(t, err)

	sessionReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	sessionReq.Header.Add("Content-Type", "application/json")

	sessionResp, err := client.Do(sessionReq)
	require.NoError(t, err)
	defer sessionResp.Body.Close()

	require.Equal(t, http.StatusCreated, sessionResp.StatusCode)

	var sessionResponse struct {
		SessionID string `json:"session_id"`
		Questions []struct {
			ID           string   `json:"question_id"`
			QuestionType string   `json:"question_type"`
			Topic        string   `json:"topic"`
			Subject      string   `json:"subject"`
			Variants     []string `json:"variants"`
		} `json:"questions"`
		Topics []string `json:"topics"`
	}

	sessionBody, err := io.ReadAll(sessionResp.Body)
	require.NoError(t, err)

	err = json.Unmarshal(sessionBody, &sessionResponse)
	require.NoError(t, err)

	require.NotEmpty(t, sessionResponse.SessionID)

	var answers []UserAnswerDTO
	for _, question := range sessionResponse.Questions {
		answers = append(answers, UserAnswerDTO{
			QuestionID: question.ID,
			Answers:    question.Variants[:1],
		})
	}

	completeBody := UserAnswersListDTO{
		AnswersList: answers,
	}

	completeJSON, err := json.Marshal(completeBody)
	require.NoError(t, err)

	completeURL := fmt.Sprintf("%s/%s/complete_session", baseURL, sessionResponse.SessionID)
	completeReq, err := http.NewRequest(http.MethodPost, completeURL, bytes.NewReader(completeJSON))
	require.NoError(t, err)

	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusOK, completeResp.StatusCode)

	time.Sleep(2 * time.Second)

	reportURL := "http://localhost:8070/reporting/v1/passed-topics"

	// RHA «Ментор получает свои отчёты»: 202 Accepted с пустым телом —
	// отчёт формируется асинхронно.
	req, err := http.NewRequest(http.MethodGet, reportURL, nil)
	require.NoError(t, err)

	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", mentorJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusAccepted, resp.StatusCode)

	reportBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Empty(t, string(reportBody))

	// RHA «Единообразное тело ошибки»: 401 без токена — с err_msg.
	noTokenReq, err := http.NewRequest(http.MethodGet, reportURL, nil)
	require.NoError(t, err)

	noTokenResp, err := client.Do(noTokenReq)
	require.NoError(t, err)
	defer noTokenResp.Body.Close()

	require.Equal(t, http.StatusUnauthorized, noTokenResp.StatusCode)
	require.Equal(t, "application/json", noTokenResp.Header.Get("Content-Type"))

	noTokenBody, err := io.ReadAll(noTokenResp.Body)
	require.NoError(t, err)

	var noTokenErrBody struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(noTokenBody, &noTokenErrBody))
	require.Equal(t, http.StatusUnauthorized, noTokenErrBody.StatusCode)
	require.NotEmpty(t, noTokenErrBody.ErrMsg)

	// RHA «Отчёты без права недоступны»: студент без права get_report — 403 с err_msg.
	// Студент без группы: отчёт по нему не формируется, побочных отправок нет.
	noRightID, noRightJWT := createUser(t, adminJWT, "Student")

	noRightReq, err := http.NewRequest(http.MethodGet, reportURL, nil)
	require.NoError(t, err)
	noRightReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", noRightJWT))

	noRightResp, err := client.Do(noRightReq)
	require.NoError(t, err)
	defer noRightResp.Body.Close()

	require.Equal(t, http.StatusForbidden, noRightResp.StatusCode)

	noRightBody, err := io.ReadAll(noRightResp.Body)
	require.NoError(t, err)

	var noRightErrBody struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.Unmarshal(noRightBody, &noRightErrBody))
	require.Equal(t, http.StatusForbidden, noRightErrBody.StatusCode)
	require.NotEmpty(t, noRightErrBody.ErrMsg)

	deleteUser(t, adminJWT, noRightID)
	deleteUser(t, adminJWT, studentID)
	deleteUser(t, adminJWT, mentorID)
}

func createMentorWithReportRights(t *testing.T, adminJWT string, fullName string) (string, string) {
	t.Helper()

	rights := []string{
		"mentor",
		"unlimited_sessions",
		"get_report",
	}

	mentorUsername := "mentor_" + uuid.NewString()[:8]
	mentorPassword := "password123"

	bodyDTO := &UserDTO{
		Username: mentorUsername,
		Password: mentorPassword,
		FullName: fullName,
		Rights:   rights,
		Contacts: map[string]string{
			"email":    "nvmaslenko@gmail.com",
			"phone":    "+7900" + uuid.NewString()[:7],
			"telegram": "164718531",
		},
	}

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(&bodyDTO)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, "http://localhost:8090/auth/v1/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", adminJWT))
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}

	var addUserRespDTO AddUserResponseDTO
	err = json.NewDecoder(resp.Body).Decode(&addUserRespDTO)
	require.NoError(t, err)

	require.NotEmpty(t, addUserRespDTO.UserID)

	mentorJWT := getNewUserJwt(t, mentorUsername, mentorPassword)

	return addUserRespDTO.UserID, mentorJWT
}

func TestCompleteSession_OwnershipForbidden(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)

	studentAID, studentAJWT := createUser(t, adminJWT, "Student")
	studentBID, studentBJWT := createUser(t, adminJWT, "Student")
	defer deleteUser(t, adminJWT, studentAID)
	defer deleteUser(t, adminJWT, studentBID)

	client := &http.Client{Timeout: timeout}

	startBody, err := json.Marshal(map[string]interface{}{"topics": []string{"Базы данных"}})
	require.NoError(t, err)

	startReq, err := http.NewRequest(http.MethodPost, baseURL+"/start_session", bytes.NewReader(startBody))
	require.NoError(t, err)
	startReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentAJWT))
	startReq.Header.Add("Content-Type", "application/json")

	startResp, err := client.Do(startReq)
	require.NoError(t, err)
	defer startResp.Body.Close()
	require.Equal(t, http.StatusCreated, startResp.StatusCode)

	var session struct {
		SessionID string `json:"session_id"`
	}
	require.NoError(t, json.NewDecoder(startResp.Body).Decode(&session))
	require.NotEmpty(t, session.SessionID)

	completeBody, err := json.Marshal(UserAnswersListDTO{})
	require.NoError(t, err)

	completeReq, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/%s/complete_session", baseURL, session.SessionID), bytes.NewReader(completeBody))
	require.NoError(t, err)
	completeReq.Header.Add("Authorization", fmt.Sprintf("Bearer %s", studentBJWT))
	completeReq.Header.Add("Content-Type", "application/json")

	completeResp, err := client.Do(completeReq)
	require.NoError(t, err)
	defer completeResp.Body.Close()

	require.Equal(t, http.StatusForbidden, completeResp.StatusCode)
}
