//go:build KVS_TEST_L2

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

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
