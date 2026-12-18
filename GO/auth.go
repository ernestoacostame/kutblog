package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

type User struct {
	Username         string   `json:"username"`
	Name             string   `json:"name"`
	Email            string   `json:"email"`
	Password         string   `json:"password"`
	Role             string   `json:"role"`
	Status           string   `json:"status"`
	Avatar           string   `json:"avatar,omitempty"`
	Bio              string   `json:"bio,omitempty"`
	TwoFactorEnabled bool     `json:"two_factor_enabled,omitempty"`
	TwoFactorSecret  string   `json:"two_factor_secret,omitempty"`
	RecoveryCodes    []string `json:"recovery_codes,omitempty"`
	LastLogin        string   `json:"last_login,omitempty"`
	CreatedAt        string   `json:"created_at,omitempty"`
}

const sessionCookieName = "kutblog_session"

type AuthManager struct {
	dataDir string
	secret  []byte
}

func NewAuthManager(dataDir, secret string) *AuthManager {
	if secret == "" || secret == "CAMBIA_ESTE_SECRETO_LARGO_Y_ALEATORIO" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		secret = hex.EncodeToString(buf)
	}
	return &AuthManager{dataDir: dataDir, secret: []byte(secret)}
}

func (a *AuthManager) GetUser(username string) *User {
	clean := filepath.Base(strings.TrimSpace(username))
	if clean == "" || clean == "." || clean == ".." {
		return nil
	}
	fp := filepath.Join(a.dataDir, "content", "users", clean+".json")
	b, err := os.ReadFile(fp)
	if err != nil {
		return nil
	}
	var u User
	if err := json.Unmarshal(b, &u); err != nil {
		return nil
	}
	return &u
}

func verifyPHPPassword(password, hash string) bool {
	if hash == "" {
		return false
	}
	// Bcrypt ($2y$, $2a$, $2b$)
	if strings.HasPrefix(hash, "$2y$") || strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") {
		norm := "$2a$" + hash[4:]
		return bcrypt.CompareHashAndPassword([]byte(norm), []byte(password)) == nil
	}
	// Argon2id ($argon2id$v=19$m=65536,t=4,p=2$salt$hash)
	if strings.HasPrefix(hash, "$argon2id$") {
		parts := strings.Split(hash, "$")
		if len(parts) != 6 {
			return false
		}
		var mem, timeCost uint32
		var threads uint8
		for _, kv := range strings.Split(parts[3], ",") {
			p := strings.SplitN(kv, "=", 2)
			if len(p) != 2 {
				continue
			}
			v, _ := strconv.Atoi(p[1])
			switch p[0] {
			case "m":
				mem = uint32(v)
			case "t":
				timeCost = uint32(v)
			case "p":
				threads = uint8(v)
			}
		}
		salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
		expected, err2 := base64.RawStdEncoding.DecodeString(parts[5])
		if err1 != nil || err2 != nil || len(expected) == 0 {
			return false
		}
		got := argon2.IDKey([]byte(password), salt, timeCost, mem, threads, uint32(len(expected)))
		return subtle.ConstantTimeCompare(got, expected) == 1
	}
	return false
}

func (a *AuthManager) Authenticate(username, password string, bc *BlogConfig) (*User, bool) {
	u := a.GetUser(username)
	if u != nil && u.Status != "blocked" && u.Status != "suspended" && verifyPHPPassword(password, u.Password) {
		u.LastLogin = time.Now().Format(time.RFC3339)
		_ = a.SaveUser(u)
		return u, true
	}
	if bc != nil && bc.AdminUser != "" && strings.EqualFold(username, bc.AdminUser) && verifyPHPPassword(password, bc.AdminPass) {
		return &User{Username: bc.AdminUser, Name: bc.AdminUser, Role: "admin", Status: "active"}, true
	}
	return nil, false
}

func (a *AuthManager) SaveUser(u *User) error {
	if u == nil || u.Username == "" {
		return fmt.Errorf("usuario inválido")
	}
	dir := filepath.Join(a.dataDir, "content", "users")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(u, "", "    ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, filepath.Base(u.Username)+".json"), b, 0o644)
}

func (a *AuthManager) ListUsers() []User {
	dir := filepath.Join(a.dataDir, "content", "users")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []User
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var u User
		if json.Unmarshal(b, &u) == nil {
			if u.Status == "" {
				u.Status = "active"
			}
			if u.Role == "" {
				u.Role = "author"
			}
			out = append(out, u)
		}
	}
	return out
}

func (a *AuthManager) HasPermission(username, perm string) bool {
	u := a.GetUser(username)
	role := "admin"
	if u != nil && u.Role != "" {
		role = strings.ToLower(u.Role)
	}
	switch role {
	case "admin":
		return true
	case "editor":
		return perm != "manage_users" && perm != "manage_plugins" && perm != "manage_settings"
	case "author":
		return perm == "edit_own" || perm == "upload_media"
	default:
		return false
	}
}

func (a *AuthManager) GenerateCSRF(username string) string {
	bucket := time.Now().Unix() / 3600
	payload := fmt.Sprintf("%s|%d", username, bucket)
	return a.sign("csrf:" + payload)
}

func (a *AuthManager) VerifyCSRF(username, token string) bool {
	if token == "" || username == "" {
		return false
	}
	nowBucket := time.Now().Unix() / 3600
	for b := nowBucket - 12; b <= nowBucket+1; b++ {
		expected := a.sign(fmt.Sprintf("csrf:%s|%d", username, b))
		if hmac.Equal([]byte(expected), []byte(token)) {
			return true
		}
	}
	return false
}

func (a *AuthManager) sign(payload string) string {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *AuthManager) SetSessionCookie(w http.ResponseWriter, r *http.Request, username string, rememberDays int) {
	if rememberDays <= 0 {
		rememberDays = 30
	}
	exp := time.Now().Add(time.Duration(rememberDays) * 24 * time.Hour).Unix()
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%d", username, exp)))
	val := payload + "." + a.sign(payload)
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    val,
		Path:     "/",
		Expires:  time.Unix(exp, 0),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *AuthManager) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *AuthManager) CurrentUser(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return ""
	}
	if !hmac.Equal([]byte(a.sign(parts[0])), []byte(parts[1])) {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ""
	}
	fields := strings.SplitN(string(raw), "|", 2)
	if len(fields) != 2 {
		return ""
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return ""
	}
	return fields[0]
}
