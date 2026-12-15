package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func newAuth(t *testing.T) *Authenticator {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte("s3cret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return New("admin", string(h), []byte("0123456789abcdef0123456789abcdef"), time.Hour)
}

func TestLoginAndVerify(t *testing.T) {
	a := newAuth(t)
	if _, _, err := a.Login("admin", "wrong"); err != ErrInvalidCredentials {
		t.Fatalf("wrong password: %v", err)
	}
	if _, _, err := a.Login("root", "s3cret"); err != ErrInvalidCredentials {
		t.Fatalf("wrong user: %v", err)
	}
	tok, user, err := a.Login("admin", "s3cret")
	if err != nil || user.Name != "admin" {
		t.Fatalf("login: %v %+v", err, user)
	}
	got, err := a.Verify(tok)
	if err != nil || got.Name != "admin" || got.Role != "admin" {
		t.Fatalf("verify: %v %+v", err, got)
	}
}

func TestExpiredAndForeignTokensAreRejected(t *testing.T) {
	a := newAuth(t)
	tok, _, _ := a.Login("admin", "s3cret")
	a.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if _, err := a.Verify(tok); err == nil {
		t.Fatal("expired token accepted")
	}
	other := newAuth(t)
	other.secret = []byte("ffffffffffffffffffffffffffffffff")
	tok2, _, _ := other.Login("admin", "s3cret")
	if _, err := newAuth(t).Verify(tok2); err == nil {
		t.Fatal("token signed with another secret accepted")
	}
	// "alg: none" must never be accepted.
	if _, err := a.Verify("eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJzdWIiOiJhZG1pbiIsImV4cCI6OTk5OTk5OTk5OX0."); err == nil {
		t.Fatal("unsigned token accepted")
	}
}

func TestRequireAcceptsCookieAndBearer(t *testing.T) {
	a := newAuth(t)
	tok, _, _ := a.Login("admin", "s3cret")
	h := a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _ := UserFrom(r.Context())
		_, _ = w.Write([]byte(u.Name))
	}))

	for name, setup := range map[string]func(*http.Request){
		"cookie": func(r *http.Request) { r.AddCookie(&http.Cookie{Name: CookieName, Value: tok}) },
		"bearer": func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) },
	} {
		r := httptest.NewRequest("GET", "/", nil)
		setup(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.String() != "admin" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
}
