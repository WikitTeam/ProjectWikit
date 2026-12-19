package mount

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithFrameInsertsShadowRoot(t *testing.T) {
	page := []byte(`<html><body><pwikit-site-frame side="nav:scpper"><main>x</main></pwikit-site-frame></body></html>`)
	var asked string
	got, ok, err := withFrame(page, func(side string) (string, error) {
		asked = side
		return "<div>frame</div>", nil
	})
	if err != nil || !ok {
		t.Fatalf("withFrame() ok = %v, err = %v, want true, nil", ok, err)
	}
	if asked != "nav:scpper" {
		t.Errorf("side = %q, want %q", asked, "nav:scpper")
	}
	want := `<pwikit-site-frame side="nav:scpper"><template shadowrootmode="open"><div>frame</div></template><main>`
	if !strings.Contains(string(got), want) {
		t.Errorf("withFrame() = %q, want it to contain %q", got, want)
	}
}

func TestWithFrameLeavesOtherPages(t *testing.T) {
	page := []byte(`<html><body>plain</body></html>`)
	got, ok, err := withFrame(page, func(string) (string, error) { return "frame", nil })
	if err != nil || ok || string(got) != string(page) {
		t.Errorf("withFrame() = %q, %v, %v, want page unchanged", got, ok, err)
	}
}

func TestWithFrameSkipsFramedPage(t *testing.T) {
	page := []byte(`<pwikit-site-frame><template shadowrootmode="open"></template></pwikit-site-frame>`)
	_, ok, _ := withFrame(page, func(string) (string, error) { return "frame", nil })
	if ok {
		t.Error("withFrame() ok = true, want false")
	}
}

func framedProxy(t *testing.T, body, contentType string, frame func(*http.Request, string) (string, error)) *httptest.ResponseRecorder {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("ETag", `"x"`)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(upstream.Close)
	h, err := New(Config{Path: "/app/", Upstream: upstream.URL, Secret: "s", Frame: frame}, quiet())
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/app/", nil)
	req.Header.Set("Sec-Fetch-Dest", "document")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestProxyFramesDocument(t *testing.T) {
	rec := framedProxy(t, `<pwikit-site-frame side="nav:a"></pwikit-site-frame>`, "text/html; charset=utf-8",
		func(*http.Request, string) (string, error) { return "F", nil })
	if got := rec.Body.String(); !strings.Contains(got, `<template shadowrootmode="open">F</template>`) {
		t.Errorf("body = %q, want the frame inside", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("Cache-Control = %q, want %q", got, "private, no-cache")
	}
	if got := rec.Header().Get("ETag"); got != "" {
		t.Errorf("ETag = %q, want empty", got)
	}
}

func TestProxyKeepsPageWhenFrameFails(t *testing.T) {
	page := `<pwikit-site-frame></pwikit-site-frame>`
	rec := framedProxy(t, page, "text/html", func(*http.Request, string) (string, error) { return "", errors.New("down") })
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Body.String(); got != page {
		t.Errorf("body = %q, want %q", got, page)
	}
}

func TestProxyLeavesScripts(t *testing.T) {
	body := `<pwikit-site-frame></pwikit-site-frame>`
	rec := framedProxy(t, body, "application/javascript", func(*http.Request, string) (string, error) { return "F", nil })
	if got := rec.Body.String(); got != body {
		t.Errorf("body = %q, want %q", got, body)
	}
}
