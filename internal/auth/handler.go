package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"web_reader/internal/httputil"
)

const (
	MinPasswordBytes = 8
	MaxPasswordBytes = 72
)

type PasswordSaver func(ctx context.Context, newHash []byte, mustChange bool) error

type Option func(*Handler)

func WithMustChangePassword(required bool) Option {
	return func(h *Handler) {
		h.mustChangePassword = required
	}
}

func WithPasswordSaver(saver PasswordSaver) Option {
	return func(h *Handler) {
		h.savePassword = saver
	}
}

func WithExplicitPassword(explicit bool) Option {
	return func(h *Handler) {
		h.explicitPassword = explicit
	}
}

func WithChangePasswordLimiter(limiter *LoginLimiter) Option {
	return func(h *Handler) {
		if limiter != nil {
			h.changeLimiter = limiter
		}
	}
}

type Handler struct {
	mu                 sync.RWMutex
	changeMu           sync.Mutex
	username           string
	passwordHash       []byte
	mustChangePassword bool
	explicitPassword   bool
	savePassword       PasswordSaver
	store              *Store
	limiter            *LoginLimiter
	changeLimiter      *LoginLimiter
}

func NewHandler(username string, passwordHash []byte, store *Store, limiter *LoginLimiter, opts ...Option) *Handler {
	hashCopy := make([]byte, len(passwordHash))
	copy(hashCopy, passwordHash)
	h := &Handler{
		username:      username,
		passwordHash:  hashCopy,
		store:         store,
		limiter:       limiter,
		changeLimiter: NewLoginLimiter(20, time.Minute),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	return h
}

func (h *Handler) MustChangePassword() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.mustChangePassword
}

func (h *Handler) passwordSnapshot() ([]byte, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	hashCopy := make([]byte, len(h.passwordHash))
	copy(hashCopy, h.passwordHash)
	return hashCopy, h.mustChangePassword
}

// RequirePasswordChanged blocks business endpoints while the administrator is
// still using a default password that must be changed.
func (h *Handler) RequirePasswordChanged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.MustChangePassword() {
			writeJSONError(w, http.StatusForbidden, "password_change_required", "请先修改默认密码")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if !httputil.RequireSameOrigin(r) {
		writeJSONError(w, http.StatusForbidden, "invalid_origin", "Request origin is not allowed")
		return
	}
	if !h.limiter.Allow(r) {
		w.Header().Set("Retry-After", strconv.Itoa(int(h.limiter.Window().Seconds())))
		writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "Too many login attempts")
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSONError(w, http.StatusUnsupportedMediaType, "invalid_request", "Content-Type must be application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request loginRequest
	if err := decoder.Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "Invalid login request")
		return
	}
	currentHash, mustChange := h.passwordSnapshot()
	usernameOK := subtle.ConstantTimeCompare([]byte(request.Username), []byte(h.username)) == 1
	passwordOK := bcrypt.CompareHashAndPassword(currentHash, []byte(request.Password)) == nil
	if !usernameOK || !passwordOK {
		h.limiter.RecordFailure(r)
		writeJSONError(w, http.StatusUnauthorized, "invalid_credentials", "Invalid username or password")
		return
	}
	if err := h.store.Create(w, h.username); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal_error", "Unable to create session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":      true,
		"username":           h.username,
		"mustChangePassword": mustChange,
	})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if !httputil.RequireSameOrigin(r) {
		writeJSONError(w, http.StatusForbidden, "invalid_origin", "Request origin is not allowed")
		return
	}
	h.store.Destroy(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (h *Handler) Session(w http.ResponseWriter, r *http.Request) {
	if session, ok := h.store.Get(r); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":      true,
			"username":           session.Username,
			"mustChangePassword": h.MustChangePassword(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	if !httputil.RequireSameOrigin(r) {
		writeJSONError(w, http.StatusForbidden, "invalid_origin", "Request origin is not allowed")
		return
	}
	if !h.changeLimiter.Allow(r) {
		w.Header().Set("Retry-After", strconv.Itoa(int(h.changeLimiter.Window().Seconds())))
		writeJSONError(w, http.StatusTooManyRequests, "rate_limited", "尝试次数过多，请稍后再试")
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSONError(w, http.StatusUnsupportedMediaType, "invalid_request", "Content-Type must be application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request changePasswordRequest
	if err := decoder.Decode(&request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "请求参数格式不正确")
		return
	}
	if request.CurrentPassword == "" || request.NewPassword == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_request", "请填写当前密码和新密码")
		return
	}

	h.changeMu.Lock()
	defer h.changeMu.Unlock()

	currentHash, _ := h.passwordSnapshot()
	if bcrypt.CompareHashAndPassword(currentHash, []byte(request.CurrentPassword)) != nil {
		h.changeLimiter.RecordFailure(r)
		writeJSONError(w, http.StatusUnauthorized, "invalid_credentials", "当前密码不正确")
		return
	}
	if len(request.NewPassword) < MinPasswordBytes || len(request.NewPassword) > MaxPasswordBytes {
		writeJSONError(w, http.StatusBadRequest, "invalid_password", "新密码长度需在 8 到 72 字节之间")
		return
	}
	if request.NewPassword == request.CurrentPassword {
		writeJSONError(w, http.StatusBadRequest, "invalid_password", "新密码不能与当前密码相同")
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(request.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal_error", "密码加密失败")
		return
	}

	if h.savePassword != nil {
		if err := h.savePassword(r.Context(), newHash, false); err != nil {
			slog.Error("persist new admin password failed", "error", err)
			writeJSONError(w, http.StatusInternalServerError, "internal_error", "保存新密码失败")
			return
		}
	}

	h.mu.Lock()
	h.passwordHash = newHash
	h.mustChangePassword = false
	explicit := h.explicitPassword
	h.mu.Unlock()

	if explicit {
		slog.Warn("password changed via UI, but explicit --password-hash / WEB_READER_ADMIN_PASSWORD_HASH will override it on restart")
	}

	if err := h.store.ReplaceAll(w, h.username); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "internal_error", "刷新登录会话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":      true,
		"username":           h.username,
		"mustChangePassword": false,
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
