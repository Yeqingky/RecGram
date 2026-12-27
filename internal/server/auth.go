package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"github.com/Yeqingky/RecGram/internal/store"
)

const (
	adminUsername    = "admin"
	authCookieName   = "recgram_session"
	authCookieTTL    = 30 * 24 * time.Hour
	passwordUpper    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	passwordLower    = "abcdefghijklmnopqrstuvwxyz"
	passwordDigits   = "0123456789"
	passwordAlphabet = passwordUpper + passwordLower + passwordDigits
)

type authCredentials struct {
	username      string
	passwordHash  string
	sessionSecret []byte
}

func ensureAuth(st *store.Store) (authCredentials, string, bool, error) {
	saved, err := st.GetAuth()
	if err == nil {
		secret, decodeErr := base64.RawURLEncoding.DecodeString(saved.SessionSecret)
		if decodeErr != nil {
			return authCredentials{}, "", false, decodeErr
		}
		return authCredentials{
			username:      saved.Username,
			passwordHash:  saved.PasswordHash,
			sessionSecret: secret,
		}, "", false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return authCredentials{}, "", false, err
	}
	password, err := initialAdminPassword()
	if err != nil {
		return authCredentials{}, "", false, err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return authCredentials{}, "", false, err
	}
	secret, err := randomBytes(32)
	if err != nil {
		return authCredentials{}, "", false, err
	}
	secretEncoded := base64.RawURLEncoding.EncodeToString(secret)
	if err := st.CreateAuth(store.Auth{
		Username:      adminUsername,
		PasswordHash:  string(passwordHash),
		SessionSecret: secretEncoded,
	}); err != nil {
		return authCredentials{}, "", false, err
	}
	return authCredentials{
		username:      adminUsername,
		passwordHash:  string(passwordHash),
		sessionSecret: secret,
	}, password, true, nil
}

func initialAdminPassword() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("RECGRAM_ADMIN_PASSWORD")); configured != "" {
		return configured, nil
	}
	return generateAdminPassword()
}

func generateAdminPassword() (string, error) {
	lengthOffset, err := randomInt(5)
	if err != nil {
		return "", err
	}
	length := 14 + lengthOffset
	chars := make([]byte, 0, length)
	for _, group := range []string{passwordUpper, passwordLower, passwordDigits} {
		index, err := randomInt(len(group))
		if err != nil {
			return "", err
		}
		chars = append(chars, group[index])
	}
	for len(chars) < length {
		index, err := randomInt(len(passwordAlphabet))
		if err != nil {
			return "", err
		}
		chars = append(chars, passwordAlphabet[index])
	}
	for i := len(chars) - 1; i > 0; i-- {
		index, err := randomInt(i + 1)
		if err != nil {
			return "", err
		}
		chars[i], chars[index] = chars[index], chars[i]
	}
	return string(chars), nil
}

func randomInt(max int) (int, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(value.Int64()), nil
}

func randomBytes(size int) ([]byte, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return nil, err
	}
	return data, nil
}

func signSessionToken(secret []byte, username string, expiresAt int64) string {
	payload := username + "|" + strconv.FormatInt(expiresAt, 10)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	tokenPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return tokenPayload + "." + signature
}

func parseSessionToken(secret []byte, token string, now time.Time) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(payload)
	if subtle.ConstantTimeCompare(signature, mac.Sum(nil)) != 1 {
		return "", false
	}
	fields := strings.Split(string(payload), "|")
	if len(fields) != 2 {
		return "", false
	}
	expiresAt, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || expiresAt <= now.Unix() {
		return "", false
	}
	return fields[0], true
}

func (s *Server) currentAuth(c *gin.Context) (string, bool) {
	token, err := c.Cookie(authCookieName)
	if err != nil || token == "" {
		return "", false
	}
	username, ok := parseSessionToken(s.auth.sessionSecret, token, time.Now())
	if !ok || username != s.auth.username {
		return "", false
	}
	return username, true
}

func (s *Server) requireAuth(c *gin.Context) {
	if _, ok := s.currentAuth(c); !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
		return
	}
	c.Next()
}

func (s *Server) authLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username != s.auth.username ||
		bcrypt.CompareHashAndPassword([]byte(s.auth.passwordHash), []byte(req.Password)) != nil {
		writeError(c, http.StatusUnauthorized, errors.New("用户名或密码错误"))
		return
	}
	now := time.Now()
	expiresAt := now.Add(authCookieTTL)
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     authCookieName,
		Value:    signSessionToken(s.auth.sessionSecret, s.auth.username, expiresAt.Unix()),
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(authCookieTTL / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	c.JSON(http.StatusOK, gin.H{"username": s.auth.username})
}

func (s *Server) authStatus(c *gin.Context) {
	if username, ok := s.currentAuth(c); ok {
		c.JSON(http.StatusOK, gin.H{"authenticated": true, "username": username})
		return
	}
	c.JSON(http.StatusOK, gin.H{"authenticated": false})
}
