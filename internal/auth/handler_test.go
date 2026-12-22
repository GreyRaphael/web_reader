package auth

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const testBcryptCost = 10

func TestLoginSessionAndLogout(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse"), testBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(time.Hour, false)
	handler := NewHandler("admin", hash, store, NewLoginLimiter(10, time.Minute))

	loginRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"correct horse"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRequest.Header.Set("Origin", "http://example.com")
	loginResponse := httptest.NewRecorder()
	handler.Login(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", loginResponse.Code, loginResponse.Body.String())
	}
	cookies := loginResponse.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != CookieName || !cookies[0].HttpOnly {
		t.Fatalf("unexpected cookies: %#v", cookies)
	}

	sessionRequest := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	sessionRequest.AddCookie(cookies[0])
	sessionResponse := httptest.NewRecorder()
	handler.Session(sessionResponse, sessionRequest)
	if sessionResponse.Code != http.StatusOK || !bytes.Contains(sessionResponse.Body.Bytes(), []byte(`"authenticated":true`)) {
		t.Fatalf("session response = %d %s", sessionResponse.Code, sessionResponse.Body.String())
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutRequest.AddCookie(cookies[0])
	logoutRequest.Header.Set("Origin", "http://example.com")
	logoutResponse := httptest.NewRecorder()
	handler.Logout(logoutResponse, logoutRequest)
	if _, ok := store.Get(sessionRequest); ok {
		t.Fatal("session remains after logout")
	}
}

func TestLoginRejectsInvalidCredentials(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), testBcryptCost)
	handler := NewHandler("admin", hash, NewStore(time.Hour, false), NewLoginLimiter(10, time.Minute))
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"wrong"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://example.com")
	response := httptest.NewRecorder()
	handler.Login(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestLoginRejectsMissingOrigin(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), testBcryptCost)
	handler := NewHandler("admin", hash, NewStore(time.Hour, false), NewLoginLimiter(10, time.Minute))
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"secret"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.Login(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden for missing origin, status = %d", response.Code)
	}
}

func TestLoginLimiterLocksAfterFailures(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), testBcryptCost)
	handler := NewHandler("admin", hash, NewStore(time.Hour, false), NewLoginLimiter(3, time.Minute))
	for i := 0; i < 3; i++ {
		request := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"wrong"}`))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", "http://example.com")
		response := httptest.NewRecorder()
		handler.Login(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d", i, response.Code)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"secret"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "http://example.com")
	response := httptest.NewRecorder()
	handler.Login(response, request)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("expected rate limit after 3 failures, status = %d", response.Code)
	}
}

func TestChangePasswordAndRequirePasswordChanged(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("Admin1984"), testBcryptCost)
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(time.Hour, false)
	var savedHash []byte
	savedMustChange := true
	saveErr := errors.New("disk full")

	handler := NewHandler(
		"admin",
		hash,
		store,
		NewLoginLimiter(10, time.Minute),
		WithMustChangePassword(true),
		WithPasswordSaver(func(_ context.Context, h []byte, mc bool) error {
			if saveErr != nil {
				return saveErr
			}
			savedHash = append([]byte(nil), h...)
			savedMustChange = mc
			return nil
		}),
	)

	// Login reports mustChangePassword=true.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"Admin1984"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", "http://example.com")
	loginResp := httptest.NewRecorder()
	handler.Login(loginResp, loginReq)
	if loginResp.Code != http.StatusOK || !bytes.Contains(loginResp.Body.Bytes(), []byte(`"mustChangePassword":true`)) {
		t.Fatalf("login response = %d %s", loginResp.Code, loginResp.Body.String())
	}
	oldCookie := loginResp.Result().Cookies()[0]

	// RequirePasswordChanged blocks business endpoints.
	protected := handler.RequirePasswordChanged(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	blockedResp := httptest.NewRecorder()
	protected.ServeHTTP(blockedResp, httptest.NewRequest(http.MethodGet, "/api/workspace", nil))
	if blockedResp.Code != http.StatusForbidden || !bytes.Contains(blockedResp.Body.Bytes(), []byte(`"password_change_required"`)) {
		t.Fatalf("blocked response = %d %s", blockedResp.Code, blockedResp.Body.String())
	}

	// Failed saver must not mutate in-memory state.
	failChangeReq := httptest.NewRequest(http.MethodPost, "/api/auth/change-password", bytes.NewBufferString(`{"currentPassword":"Admin1984","newPassword":"NewStrongPassword"}`))
	failChangeReq.Header.Set("Content-Type", "application/json")
	failChangeReq.Header.Set("Origin", "http://example.com")
	failChangeReq.AddCookie(oldCookie)
	failChangeResp := httptest.NewRecorder()
	handler.ChangePassword(failChangeResp, failChangeReq)
	if failChangeResp.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when saver fails, got %d %s", failChangeResp.Code, failChangeResp.Body.String())
	}
	if !handler.MustChangePassword() {
		t.Fatal("mustChangePassword was cleared despite saver error")
	}

	// Successful change clears mustChangePassword, persists hash, and rotates session.
	saveErr = nil
	okReq := httptest.NewRequest(http.MethodPost, "/api/auth/change-password", bytes.NewBufferString(`{"currentPassword":"Admin1984","newPassword":"NewStrongPassword"}`))
	okReq.Header.Set("Content-Type", "application/json")
	okReq.Header.Set("Origin", "http://example.com")
	okReq.AddCookie(oldCookie)
	okResp := httptest.NewRecorder()
	handler.ChangePassword(okResp, okReq)
	if okResp.Code != http.StatusOK || !bytes.Contains(okResp.Body.Bytes(), []byte(`"mustChangePassword":false`)) {
		t.Fatalf("change password response = %d %s", okResp.Code, okResp.Body.String())
	}
	if savedMustChange || bcrypt.CompareHashAndPassword(savedHash, []byte("NewStrongPassword")) != nil {
		t.Fatal("saver did not receive updated hash with mustChange=false")
	}
	if handler.MustChangePassword() {
		t.Fatal("expected mustChangePassword=false after change")
	}

	oldSessionReq := httptest.NewRequest(http.MethodGet, "/api/auth/session", nil)
	oldSessionReq.AddCookie(oldCookie)
	if _, ok := store.Get(oldSessionReq); ok {
		t.Fatal("old session remained valid after password change")
	}

	allowedResp := httptest.NewRecorder()
	protected.ServeHTTP(allowedResp, httptest.NewRequest(http.MethodGet, "/api/workspace", nil))
	if allowedResp.Code != http.StatusOK {
		t.Fatalf("expected 200 after password change, got %d", allowedResp.Code)
	}
}
