package googlecal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	cal "google.golang.org/api/calendar/v3"
	oauth "google.golang.org/api/oauth2/v2"
	"google.golang.org/api/option"
)

type Client struct {
	ClientID, ClientSecret, RedirectURL string
	Transport                           http.RoundTripper
}

type Grant struct {
	Subject, Email, Refresh string
}

func (c Client) config(read bool) oauth2.Config {
	scopes := []string{oauth.OpenIDScope, oauth.UserinfoEmailScope}
	if read {
		scopes = append(scopes, cal.CalendarCalendarlistReadonlyScope, cal.CalendarEventsReadonlyScope)
	} else {
		scopes = append(scopes, cal.CalendarAppCreatedScope)
	}
	endpoint := google.Endpoint
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	return oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: c.RedirectURL, Scopes: scopes, Endpoint: endpoint}
}

func (c Client) Consent(read bool, state, verifier string) string {
	config := c.config(read)
	return config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "select_account consent"))
}
func (c Client) httpClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second, Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func grantError(err error) error {
	var failure *oauth2.RetrieveError
	if errors.As(err, &failure) && failure.ErrorCode == "invalid_grant" {
		return ErrGrant
	}
	return ErrRetry
}

// Exchange is called once, after a durable state claim. The authorization
// code, verifier and access token never enter a response or an error string.
func (c Client) Exchange(ctx context.Context, read bool, code, verifier string) (Grant, error) {
	cfg := c.config(read)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.httpClient())
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Grant{}, grantError(err)
	}
	raw, _ := token.Extra("scope").(string)
	scopes := strings.Fields(raw)
	for _, scope := range cfg.Scopes {
		if !slices.Contains(scopes, scope) {
			return Grant{}, ErrGrant
		}
	}
	if token.RefreshToken == "" {
		return Grant{}, ErrGrant
	}
	userService, err := oauth.NewService(ctx, option.WithHTTPClient(oauth2.NewClient(ctx, oauth2.StaticTokenSource(token))))
	if err == nil {
		user, readErr := userService.Userinfo.Get().Context(ctx).Do()
		if readErr == nil && user.Id != "" && user.Email != "" && user.VerifiedEmail != nil && *user.VerifiedEmail {
			return Grant{Subject: user.Id, Email: user.Email, Refresh: token.RefreshToken}, nil
		}
	}
	return Grant{}, ErrGrant
}
func (c Client) Service(ctx context.Context, g Grant) (*cal.Service, error) {
	cfg := c.config(false)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.httpClient())
	token, err := cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: g.Refresh}).Token()
	if err != nil {
		return nil, grantError(err)
	}
	return cal.NewService(ctx, option.WithHTTPClient(oauth2.NewClient(ctx, oauth2.StaticTokenSource(token))))
}

func (c Client) Revoke(ctx context.Context, g Grant) error {
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader(url.Values{"token": {g.Refresh}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient().Do(r)
	if err != nil {
		return ErrRetry
	}
	revoked := resp.StatusCode == http.StatusOK
	if resp.StatusCode == http.StatusBadRequest {
		var result struct{ Error string }
		if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) == nil && result.Error == "invalid_token" {
			revoked = true
		}
	}
	if resp.Body.Close() != nil || !revoked {
		return ErrRetry
	}
	return nil
}

// Create must only follow a newly committed pending marker. No retry path
// may call this function. Recovery checks the known marker using calendars.get.
func (d Destination) Create(ctx context.Context, s *cal.Service) (string, error) {
	if d.CalendarID != "" || d.Subject == "" || d.Marker == "" {
		return "", ErrUnsafe
	}
	created, err := s.Calendars.Insert(&cal.Calendar{Summary: "Sneat App", Description: d.description(), TimeZone: "UTC"}).Context(ctx).Do()
	if err != nil || created.Id == "" || created.Description != d.description() {
		return "", ErrUnsafe
	}
	return created.Id, nil
}
func (d Destination) Verify(ctx context.Context, s *cal.Service) error { return d.verify(ctx, s) }
