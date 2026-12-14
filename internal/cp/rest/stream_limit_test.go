package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

func TestStreamLimiterCapsPerPrincipalAndTotal(t *testing.T) {
	l := newStreamLimiter()
	a, b := model.SubjectID{1}, model.SubjectID{2}
	var releases []func()
	for range streamsPerPrincipal {
		release, ok := l.claim(a)
		if !ok {
			t.Fatal("claim under the per-principal cap was refused")
		}
		releases = append(releases, release)
	}
	if _, ok := l.claim(a); ok {
		t.Fatal("claim over the per-principal cap was admitted")
	}
	if _, ok := l.claim(b); !ok {
		t.Fatal("another principal was refused")
	}
	releases[0]()
	releases[0]()
	if _, ok := l.claim(a); !ok {
		t.Fatal("claim after release was refused")
	}
	if _, ok := l.claim(a); ok {
		t.Fatal("a repeated release freed more than one slot")
	}

	l = newStreamLimiter()
	for i := range streamsTotal {
		if _, ok := l.claim(model.SubjectID{byte(i), 1}); !ok {
			t.Fatalf("claim %d under the total cap was refused", i)
		}
	}
	if _, ok := l.claim(model.SubjectID{0xff, 2}); ok {
		t.Fatal("claim over the total cap was admitted")
	}
}

func TestNDJSONStreamsAreCappedPerPrincipal(t *testing.T) {
	f := newWebFixture(t)
	api := f.routers(t, webOrigin).management
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	cookie, _ := webLogin(t, api, webOrigin)

	// open returns the status of a stream open; an admitted stream stays open until its context ends.
	open := func(ctx context.Context) (status int, header http.Header, body []byte) {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+webLogsPath+"?follow=true", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host, r.Header = "manage.example.test", browser(cookie)
		r.Header.Set("Accept", "application/x-ndjson")
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode == http.StatusOK {
			t.Cleanup(func() { _ = response.Body.Close() })
			return response.StatusCode, response.Header, nil
		}
		defer func() { _ = response.Body.Close() }()
		body, _ = io.ReadAll(response.Body)
		return response.StatusCode, response.Header, body
	}
	var cancels []context.CancelFunc
	for i := range streamsPerPrincipal {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		cancels = append(cancels, cancel)
		if status, _, _ := open(ctx); status != http.StatusOK {
			t.Fatalf("stream %d: %d", i, status)
		}
	}

	status, header, body := open(t.Context())
	var problem struct{ Code string }
	if status != http.StatusTooManyRequests || header.Get("Retry-After") == "" ||
		json.Unmarshal(body, &problem) != nil || problem.Code != string(errcode.AUTH004) {
		t.Fatalf("stream over the cap: %d %v %s", status, header, body)
	}

	cancels[0]()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		if status, _, _ := open(ctx); status == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no stream slot freed after a stream was closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
