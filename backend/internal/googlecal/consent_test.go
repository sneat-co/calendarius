package googlecal

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
	cal "google.golang.org/api/calendar/v3"
)

func TestConsent(t *testing.T) {
	ctx := t.Context()
	c := Client{ClientID: "app", ClientSecret: "private-client", RedirectURL: "https://api.example/calendar/callback"}
	require.ErrorIs(t, c.httpClient().CheckRedirect(nil, nil), http.ErrUseLastResponse)
	verifier := oauth2.GenerateVerifier()
	var scopes string
	mode := ""
	c.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		require.NotContains(t, r.URL.String(), "private-")
		if mode == "offline" {
			return nil, errors.New("private-cause")
		}
		if strings.HasSuffix(r.URL.Path, "/token") {
			require.NoError(t, r.ParseForm())
			if mode == "expired" {
				return response(400, map[string]string{"error": "invalid_grant"})
			}
			if r.PostForm.Get("grant_type") == "authorization_code" {
				require.Equal(t, verifier, r.PostForm.Get("code_verifier"))
				require.Equal(t, c.RedirectURL, r.PostForm.Get("redirect_uri"))
			}
			refresh := "private-refresh"
			if mode == "no-refresh" {
				refresh = ""
			}
			return response(200, map[string]any{"access_token": "private-access", "refresh_token": refresh, "scope": scopes, "token_type": "Bearer", "expires_in": 3600})
		}
		if strings.HasSuffix(r.URL.Path, "/revoke") {
			require.Equal(t, "private-refresh", r.PostFormValue("token"))
			if mode == "denied" {
				return apiError(500, "busy")
			}
			return response(200, nil)
		}
		require.Equal(t, "Bearer private-access", r.Header.Get("Authorization"))
		if strings.Contains(r.URL.Path, "userinfo") {
			return response(200, map[string]any{"id": "account", "email": "a@example.com", "verified_email": mode != "bad-user"})
		}
		if mode == "denied" {
			return apiError(500, "busy")
		}
		if r.Method == "POST" {
			var calData cal.Calendar
			require.NoError(t, json.NewDecoder(r.Body).Decode(&calData))
			require.Equal(t, destination().description(), calData.Description)
		}
		return response(200, cal.Calendar{Id: "secondary", Description: destination().description()})
	})
	for _, read := range []bool{false, true} {
		u, err := url.Parse(c.Consent(read, "attempt", verifier))
		require.NoError(t, err)
		require.Equal(t, "S256", u.Query().Get("code_challenge_method"))
		require.Equal(t, "attempt", u.Query().Get("state"))
		require.NotContains(t, u.String(), verifier)
		scopes = u.Query().Get("scope")
		require.Equal(t, read, strings.Contains(scopes, cal.CalendarEventsReadonlyScope))
		require.Equal(t, !read, strings.Contains(scopes, cal.CalendarAppCreatedScope))
		grant, err := c.Exchange(ctx, read, "code", verifier)
		require.NoError(t, err)
		require.Equal(t, Grant{Subject: "account", Email: "a@example.com", Refresh: "private-refresh"}, grant)
	}
	_, err := c.Exchange(ctx, false, "code", verifier)
	require.ErrorIs(t, err, ErrGrant)
	for _, failure := range []string{"expired", "offline", "no-refresh", "bad-user"} {
		mode = failure
		_, err = c.Exchange(ctx, true, "code", verifier)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private")
	}
	grant := Grant{Refresh: "private-refresh"}
	mode = "expired"
	_, err = c.Service(ctx, grant)
	require.ErrorIs(t, err, ErrGrant)
	mode = ""
	s, err := c.Service(ctx, grant)
	require.NoError(t, err)
	d := destination()
	require.NoError(t, d.Verify(ctx, s))
	_, err = d.Create(ctx, s)
	require.ErrorIs(t, err, ErrUnsafe)
	d.CalendarID = ""
	id, err := d.Create(ctx, s)
	require.NoError(t, err)
	require.Equal(t, "secondary", id)
	require.NoError(t, c.Revoke(ctx, grant))
	mode = "denied"
	_, err = d.Create(ctx, s)
	require.ErrorIs(t, err, ErrUnsafe)
	require.ErrorIs(t, c.Revoke(ctx, grant), ErrRetry)
	mode = "offline"
	require.ErrorIs(t, c.Revoke(ctx, grant), ErrRetry)
}
