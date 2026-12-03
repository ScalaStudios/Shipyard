package oidc

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/egress"
)

func TestClaimBool(t *testing.T) {
	cases := []struct {
		in   any
		want bool
	}{
		{true, true},
		{false, false},
		{"true", true},
		{"false", false},
		{"", false},
		{nil, false},
		{float64(1), false},
	}
	for _, c := range cases {
		if got := claimBool(c.in); got != c.want {
			t.Fatalf("claimBool(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestExchangeTreatsMissingOrFalseEmailVerifiedAsUnverified(t *testing.T) {
	egress.SetAllowlistSource(func(context.Context) string { return "127.0.0.1" })
	cases := []struct {
		name     string
		kind     ProviderKind
		claims   string
		userinfo string
		want     bool
	}{
		{"gitea explicit false", KindGitea, `{"sub":"1","email":"a@x.test","email_verified":false,"preferred_username":"a"}`, `{}`, false},
		{"forgejo missing claim", KindForgejo, `{"sub":"1","email":"a@x.test","preferred_username":"a"}`, `{}`, false},
		{"gitlab missing claim", KindGitLab, `{"sub":"1","email":"a@x.test","preferred_username":"a"}`, `{}`, false},
		{"entra missing claim", KindEntra, `{"sub":"1","email":"a@x.test","preferred_username":"a"}`, `{}`, false},
		{"userinfo verifies another email", KindOIDC, `{"sub":"1","email":"a@x.test"}`, `{"email":"b@x.test","email_verified":true,"preferred_username":"a"}`, false},
		{"gitea explicit true", KindGitea, `{"sub":"1","email":"a@x.test","email_verified":true,"preferred_username":"a"}`, `{}`, true},
		{"userinfo verifies same email", KindOIDC, `{"sub":"1","email":"a@x.test"}`, `{"email":"A@x.test","email_verified":true,"preferred_username":"a"}`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			idToken := "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString([]byte(c.claims)) + ".sig"
			idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(r.URL.Path, "token") {
					_, _ = fmt.Fprintf(w, `{"access_token":"at","id_token":%q}`, idToken)
					return
				}
				_, _ = w.Write([]byte(c.userinfo))
			}))
			defer idp.Close()
			s := New([]ProviderConfig{{Name: "idp", Kind: c.kind, Issuer: idp.URL, ClientID: "c", ClientSecret: "s", RedirectURL: "http://shipyard.test/cb"}})
			_, state, err := s.AuthURL("idp")
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.Exchange(context.Background(), "idp", "code", state)
			if err != nil {
				t.Fatal(err)
			}
			if res.EmailVerified != c.want {
				t.Fatalf("EmailVerified = %v, want %v (email %q)", res.EmailVerified, c.want, res.Email)
			}
		})
	}
}
