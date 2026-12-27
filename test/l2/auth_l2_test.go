//go:build KVS_TEST_L2

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	authBaseURL = "http://localhost:8090/auth/v1"
)

func TestDynamicRegistration(t *testing.T) {
	t.Parallel()

	type DynamicRegistrationDTO struct {
		UserID   string `json:"id"`
		Provider string `json:"provider"`
	}

	body := DynamicRegistrationDTO{
		UserID:   "nvmaslenko@yandex.com",
		Provider: "email",
	}

	data, err := json.Marshal(body)
	require.NoError(t, err)

	client := &http.Client{Timeout: 30 * time.Second}

	req, err := http.NewRequest(http.MethodPost, authBaseURL+"/dynamic-registration", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestDynamicRegistration_Failure_AlreadyExists(t *testing.T) {
	t.Parallel()

	type DynamicRegistrationDTO struct {
		UserID   string `json:"id"`
		Provider string `json:"provider"`
	}

	body := DynamicRegistrationDTO{
		UserID:   "mentor1@kvs.ru",
		Provider: "email",
	}

	data, err := json.Marshal(body)
	require.NoError(t, err)

	client := &http.Client{Timeout: 30 * time.Second}

	req, err := http.NewRequest(http.MethodPost, authBaseURL+"/dynamic-registration", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestAuthEndpoints_TokenSemantics(t *testing.T) {
	t.Parallel()

	client := &http.Client{Timeout: 30 * time.Second}

	tests := []struct {
		name       string
		path       string
		authHeader string
		wantStatus int
	}{
		{
			name:       "invalid token on protected endpoint",
			path:       "/users",
			authHeader: "Bearer invalid-token",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "missing token on protected endpoint",
			path:       "/users",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			req, err := http.NewRequest(http.MethodGet, authBaseURL+tc.path, nil)
			require.NoError(it, err)
			if tc.authHeader != "" {
				req.Header.Add("Authorization", tc.authHeader)
			}

			resp, err := client.Do(req)
			require.NoError(it, err)
			defer func() {
				require.NoError(it, resp.Body.Close())
			}()

			require.Equal(it, tc.wantStatus, resp.StatusCode)
			require.Equal(it, "application/json", resp.Header.Get("Content-Type"))

			var body struct {
				StatusCode int    `json:"status_code"`
				ErrMsg     string `json:"err_msg"`
			}
			require.NoError(it, json.NewDecoder(resp.Body).Decode(&body))
			require.Equal(it, tc.wantStatus, body.StatusCode)
			require.NotEmpty(it, body.ErrMsg)
		})
	}
}

func TestSignin_WrongPassword(t *testing.T) {
	t.Parallel()

	type AuthData struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	data, err := json.Marshal(&AuthData{Username: "admin@kvs.ru", Password: "wrong-password"})
	require.NoError(t, err)

	client := &http.Client{Timeout: 30 * time.Second}

	resp, err := client.Post(authBaseURL+"/signin", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	var body struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, http.StatusUnauthorized, body.StatusCode)
	require.Equal(t, "unauthorized", body.ErrMsg)
}

func TestSignin_OldLoginField(t *testing.T) {
	t.Parallel()

	// Only the old field: the required username stays empty (spec "Старые поля в запросе").
	type AuthData struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}

	data, err := json.Marshal(&AuthData{Login: "admin@kvs.ru", Password: "password123"})
	require.NoError(t, err)

	client := &http.Client{Timeout: 30 * time.Second}

	resp, err := client.Post(authBaseURL+"/signin", "application/json", bytes.NewReader(data))
	require.NoError(t, err)
	defer func() {
		err = resp.Body.Close()
		require.NoError(t, err)
	}()

	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	var body struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, http.StatusBadRequest, body.StatusCode)
	require.Equal(t, "invalid param", body.ErrMsg)
}

func Test_GetMentorGroups_NoGroups(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, mentorJWT := createMentorWithReadableName(t, adminJWT, "Ментор без групп")
	defer deleteUser(t, adminJWT, mentorID)

	client := &http.Client{Timeout: 30 * time.Second}

	req, err := http.NewRequest(http.MethodGet, authBaseURL+"/mentor-groups", nil)
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+mentorJWT)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	require.JSONEq(t, "[]", string(body))
}

func Test_GetMentorGroups_OldPathNotFound(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	// The {user_id} path parameter is gone: the router answers 404.
	req, err := http.NewRequest(http.MethodGet, authBaseURL+"/some-user-id/mentor-groups", nil)
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)

	client := &http.Client{Timeout: 30 * time.Second}

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	var body struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, http.StatusNotFound, body.StatusCode)
	require.Equal(t, "not found", body.ErrMsg)
}

func addUserRaw(t *testing.T, adminJWT string, user *UserDTO) *http.Response {
	t.Helper()

	client := &http.Client{Timeout: timeout}
	data, err := json.Marshal(user)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, authBaseURL+"/add-user", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, resp.Body.Close())
	})

	return resp
}

func decodeErrorBody(t *testing.T, resp *http.Response, wantStatus int, wantMsg string) {
	t.Helper()
	t.Cleanup(func() { _ = resp.Body.Close() })

	require.Equal(t, wantStatus, resp.StatusCode)
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))

	var body struct {
		StatusCode int    `json:"status_code"`
		ErrMsg     string `json:"err_msg"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, wantStatus, body.StatusCode)
	require.Equal(t, wantMsg, body.ErrMsg)
}

type userListItem struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Rights   []string `json:"rights"`
}

const seedAdminUsername = "admin@kvs.ru"

func listUsers(t *testing.T, adminJWT string) []userListItem {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, authBaseURL+"/users", nil)
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, resp.Body.Close())
	}()

	require.Equal(t, http.StatusOK, resp.StatusCode)

	var users []userListItem
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&users))

	return users
}

func adminsOf(users []userListItem) []userListItem {
	admins := make([]userListItem, 0, 1)
	for _, user := range users {
		if slices.Contains(user.Rights, "admin") {
			admins = append(admins, user)
		}
	}

	return admins
}

// seedAdminID — администратор, под которым работает getJwt.
func seedAdminID(t *testing.T, adminJWT string) string {
	t.Helper()

	for _, user := range adminsOf(listUsers(t, adminJWT)) {
		if user.Username == seedAdminUsername {
			return user.ID
		}
	}
	require.Fail(t, "seed admin not found")

	return ""
}

func updateUserRaw(t *testing.T, adminJWT, userID string, body map[string]any) *http.Response {
	t.Helper()

	data, err := json.Marshal(body)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPatch,
		authBaseURL+"/update-user/"+userID, bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)
	req.Header.Add("Content-Type", "application/json")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, resp.Body.Close())
	})

	return resp
}

func addGroupRaw(t *testing.T, adminJWT, title, mentorID string) *http.Response {
	t.Helper()

	data, err := json.Marshal(map[string]string{"title": title, "mentor_id": mentorID})
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPut, authBaseURL+"/add-group", bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)
	req.Header.Add("Content-Type", "application/json")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, resp.Body.Close())
	})

	return resp
}

func TestAddUser_DuplicateName(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	user := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}

	resp := addUserRaw(t, adminJWT, user)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}
	var created AddUserResponseDTO
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))
	defer deleteUser(t, adminJWT, created.UserID)

	duplicate := &UserDTO{
		Username: user.Username,
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}

	resp = addUserRaw(t, adminJWT, duplicate)
	decodeErrorBody(t, resp, http.StatusConflict, "conflict")
}

func TestUpdateUser_BusyName(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	userA := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}
	resp := addUserRaw(t, adminJWT, userA)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	type AddUserResponseDTO struct {
		UserID string `json:"user_id"`
	}
	var createdA AddUserResponseDTO
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&createdA))
	defer deleteUser(t, adminJWT, createdA.UserID)

	userB := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}
	resp = addUserRaw(t, adminJWT, userB)
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var createdB AddUserResponseDTO
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&createdB))
	defer deleteUser(t, adminJWT, createdB.UserID)

	update := &struct {
		Username string `json:"username"`
	}{Username: userA.Username}
	data, err := json.Marshal(update)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPatch,
		authBaseURL+"/update-user/"+createdB.UserID, bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)
	req.Header.Add("Content-Type", "application/json")

	resp, err = client.Do(req)
	require.NoError(t, err)
	decodeErrorBody(t, resp, http.StatusConflict, "conflict")
}

func TestAddGroup_BusyTitle(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	mentorID, _ := createMentorWithReadableName(t, adminJWT, "Ментор для занятого названия группы")
	defer deleteUser(t, adminJWT, mentorID)

	groupDTO := &struct {
		Title    string `json:"title"`
		MentorID string `json:"mentor_id"`
	}{
		Title:    "Group_BusyTitle_" + uuid.NewString(),
		MentorID: mentorID,
	}

	client := &http.Client{Timeout: timeout}

	addGroup := func() (*http.Response, error) {
		data, err := json.Marshal(groupDTO)
		require.NoError(t, err)

		req, err := http.NewRequest(http.MethodPut, authBaseURL+"/add-group", bytes.NewReader(data))
		require.NoError(t, err)
		req.Header.Add("Authorization", "Bearer "+adminJWT)
		req.Header.Add("Content-Type", "application/json")

		return client.Do(req)
	}

	resp, err := addGroup()
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	require.NoError(t, resp.Body.Close())

	resp, err = addGroup()
	require.NoError(t, err)
	decodeErrorBody(t, resp, http.StatusConflict, "conflict")
}

func TestAddUser_UnknownGroup(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	user := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
		GroupID:  uuid.NewString(),
	}

	resp := addUserRaw(t, adminJWT, user)
	decodeErrorBody(t, resp, http.StatusNotFound, "not found")
}

func TestUpdateUser_UnknownGroup(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	userID, _ := createUser(t, adminJWT, "student")
	defer deleteUser(t, adminJWT, userID)

	update := &struct {
		GroupID string `json:"group_id"`
	}{GroupID: uuid.NewString()}
	data, err := json.Marshal(update)
	require.NoError(t, err)

	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodPatch,
		fmt.Sprintf("%s/update-user/%s", authBaseURL, userID), bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)
	req.Header.Add("Content-Type", "application/json")

	resp, err := client.Do(req)
	require.NoError(t, err)
	decodeErrorBody(t, resp, http.StatusNotFound, "not found")
}

func TestAddUser_UnknownRight(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	user := &UserDTO{
		Username: uuid.NewString(),
		Password: uuid.NewString(),
		FullName: uuid.NewString(),
		Rights:   []string{"student", "superuser"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}

	resp := addUserRaw(t, adminJWT, user)
	decodeErrorBody(t, resp, http.StatusBadRequest, "invalid param")
}

func TestAddUser_ShortPassword(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	user := &UserDTO{
		Username: uuid.NewString(),
		Password: "abc",
		FullName: uuid.NewString(),
		Rights:   []string{"student"},
		Contacts: map[string]string{"phone": uuid.NewString()},
	}

	resp := addUserRaw(t, adminJWT, user)
	decodeErrorBody(t, resp, http.StatusUnprocessableEntity, "unprocessable entity")
}

func TestUpdateUser_UnknownRight(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	userID, _ := createUser(t, adminJWT, "Student")
	defer deleteUser(t, adminJWT, userID)

	resp := updateUserRaw(t, adminJWT, userID, map[string]any{"rights": []string{"student", "superuser"}})
	decodeErrorBody(t, resp, http.StatusBadRequest, "invalid param")
}

func TestUpdateUser_ShortPassword(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	userID, _ := createUser(t, adminJWT, "Student")
	defer deleteUser(t, adminJWT, userID)

	resp := updateUserRaw(t, adminJWT, userID, map[string]any{"password": "abcde"})
	decodeErrorBody(t, resp, http.StatusUnprocessableEntity, "unprocessable entity")
}

func TestUpdateUser_EmptyPassword(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	userID, _ := createUser(t, adminJWT, "Student")
	defer deleteUser(t, adminJWT, userID)

	resp := updateUserRaw(t, adminJWT, userID, map[string]any{"password": ""})
	decodeErrorBody(t, resp, http.StatusUnprocessableEntity, "unprocessable entity")
}

func TestAddGroup_UnknownMentor(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	resp := addGroupRaw(t, adminJWT, "Group_"+uuid.NewString(), uuid.NewString())
	decodeErrorBody(t, resp, http.StatusNotFound, "not found")
}

func TestAddGroup_MentorWithoutRight(t *testing.T) {
	t.Parallel()

	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	studentID, _ := createUser(t, adminJWT, "Student")
	defer deleteUser(t, adminJWT, studentID)

	resp := addGroupRaw(t, adminJWT, "Group_"+uuid.NewString(), studentID)
	decodeErrorBody(t, resp, http.StatusUnprocessableEntity, "unprocessable entity")
}

func TestLastAdmin_UpdatesOwnUsername(t *testing.T) {
	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	adminID := seedAdminID(t, adminJWT)

	newUsername := "renamed_" + uuid.NewString()
	defer updateUserRaw(t, adminJWT, adminID, map[string]any{"username": seedAdminUsername})

	resp := updateUserRaw(t, adminJWT, adminID, map[string]any{"username": newUsername})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var renamed bool
	for _, user := range adminsOf(listUsers(t, adminJWT)) {
		if user.ID == adminID {
			renamed = true
			require.Equal(t, newUsername, user.Username)
		}
	}
	require.True(t, renamed)
}

func TestTwoAdmins_OneDeletesOwnAccount(t *testing.T) {
	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	secondID, secondJWT := createUser(t, adminJWT, "Admin")

	deleteUser(t, secondJWT, secondID)

	admins := adminsOf(listUsers(t, adminJWT))
	require.Len(t, admins, 1)
	require.Equal(t, seedAdminUsername, admins[0].Username)
}

func TestDeleteUser_LastAdmin(t *testing.T) {
	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	adminID := ""
	for _, user := range adminsOf(listUsers(t, adminJWT)) {
		if user.Username == seedAdminUsername {
			adminID = user.ID
			continue
		}
		// Стенд приводится к одному администратору и не восстанавливается.
		deleteUser(t, adminJWT, user.ID)
	}
	require.NotEmpty(t, adminID)

	req, err := http.NewRequest(http.MethodDelete, authBaseURL+"/delete-user/"+adminID, nil)
	require.NoError(t, err)
	req.Header.Add("Authorization", "Bearer "+adminJWT)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	require.NoError(t, err)

	decodeErrorBody(t, resp, http.StatusConflict, "conflict")

	require.Len(t, adminsOf(listUsers(t, adminJWT)), 1)
}

func TestUpdateUser_LastAdmin_RemovesRight(t *testing.T) {
	adminJWT := getJwt(t)
	require.NotEmpty(t, adminJWT)

	adminID := seedAdminID(t, adminJWT)

	resp := updateUserRaw(t, adminJWT, adminID, map[string]any{"rights": []string{"student"}})
	decodeErrorBody(t, resp, http.StatusConflict, "conflict")

	require.Len(t, adminsOf(listUsers(t, adminJWT)), 1)
}
