// Package auth implements the single-administrator login, session tokens and the HTTP guard.
//
// Sessions are HS256 JWTs. The browser receives them in an HttpOnly, SameSite=Strict
// cookie; API and CLI clients may send the same token as "Authorization: Bearer".
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// CookieName is the session cookie set on login.
const CookieName = "kdm_session"

// ErrInvalidCredentials is returned for any failed login, without saying which part was wrong.
var ErrInvalidCredentials = errors.New("invalid credentials")

// User is the authenticated principal attached to a request.
type User struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// Authenticator checks credentials and issues and verifies session tokens.
type Authenticator struct {
	username     string
	passwordHash []byte
	secret       []byte
	ttl          time.Duration
	now          func() time.Time
}

// New builds an Authenticator for the single administrator account.
func New(username, passwordHash string, secret []byte, ttl time.Duration) *Authenticator {
	return &Authenticator{username: username, passwordHash: []byte(passwordHash), secret: secret, ttl: ttl, now: time.Now}
}

// TTL is how long an issued session stays valid.
func (a *Authenticator) TTL() time.Duration { return a.ttl }

// Login verifies the credentials and returns a signed session token.
func (a *Authenticator) Login(username, password string) (string, User, error) {
	userOK := subtle.ConstantTimeCompare([]byte(username), []byte(a.username)) == 1
	// Always run bcrypt so a wrong username takes as long as a wrong password.
	passErr := bcrypt.CompareHashAndPassword(a.passwordHash, []byte(password))
	if !userOK || passErr != nil {
		return "", User{}, ErrInvalidCredentials
	}
	user := User{Name: a.username, Role: "admin"}
	now := a.now()
	claims := jwt.MapClaims{
		"sub":  user.Name,
		"role": user.Role,
		"iat":  now.Unix(),
		"exp":  now.Add(a.ttl).Unix(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.secret)
	return token, user, err
}

// Verify parses a session token and returns its user.
func (a *Authenticator) Verify(token string) (User, error) {
	parsed, err := jwt.Parse(token, func(t *jwt.Token) (any, error) { return a.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(a.now),
	)
	if err != nil {
		return User{}, err
	}
	claims, _ := parsed.Claims.(jwt.MapClaims)
	sub, _ := claims["sub"].(string)
	role, _ := claims["role"].(string)
	if sub == "" {
		return User{}, errors.New("token has no subject")
	}
	return User{Name: sub, Role: role}, nil
}

type ctxKey struct{}

// UserFrom returns the user the middleware attached to the context.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// Require rejects requests without a valid session with 401.
func (a *Authenticator) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := tokenFrom(r)
		user, err := a.Verify(token)
		if token == "" || err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"Login required"}}`))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	})
}

func tokenFrom(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if c, err := r.Cookie(CookieName); err == nil {
		return c.Value
	}
	return ""
}
