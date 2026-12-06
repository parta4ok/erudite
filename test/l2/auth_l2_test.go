//go:build KVS_TEST_L2

package main

import (
	"bytes"
	"encoding/json"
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
