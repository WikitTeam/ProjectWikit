package mount

import (
	"bytes"
	"html"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

const maxFramedPage = 8 << 20

var (
	frameTag  = regexp.MustCompile(`<pwikit-site-frame\b[^>]*>`)
	sideValue = regexp.MustCompile(`\sside\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

type incomingKey struct{}

func incoming(r *http.Request) *http.Request {
	if in, ok := r.Context().Value(incomingKey{}).(*http.Request); ok {
		return in
	}
	return r
}

func isDocument(r *http.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("RSC") != "" {
		return false
	}
	return r.Header.Get("Sec-Fetch-Dest") == "document" || strings.Contains(r.Header.Get("Accept"), "text/html")
}

func frameResponse(resp *http.Response, frame func(*http.Request, string) (string, error), log *slog.Logger) error {
	if resp.Request == nil || !isDocument(resp.Request) || resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "" {
		return nil
	}
	if kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); kind != "text/html" {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxFramedPage+1))
	if err != nil {
		return err
	}
	rest := resp.Body
	if len(raw) > maxFramedPage {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(raw), rest), rest}
		return nil
	}
	_ = rest.Close()
	page, ok, err := withFrame(raw, func(side string) (string, error) { return frame(incoming(resp.Request), side) })
	if err != nil {
		log.Error("mount site frame", "err", err)
		page, ok = raw, false
	}
	if ok {
		resp.Header.Del("ETag")
		resp.Header.Del("Last-Modified")
		resp.Header.Set("Cache-Control", "private, no-cache")
		resp.Header.Add("Vary", "Cookie")
	}
	resp.Body = io.NopCloser(bytes.NewReader(page))
	resp.ContentLength = int64(len(page))
	resp.Header.Set("Content-Length", strconv.Itoa(len(page)))
	return nil
}

func withFrame(page []byte, frame func(side string) (string, error)) ([]byte, bool, error) {
	loc := frameTag.FindIndex(page)
	if loc == nil || bytes.HasPrefix(page[loc[1]:], []byte("<template")) {
		return page, false, nil
	}
	side := ""
	if m := sideValue.FindSubmatch(page[loc[0]:loc[1]]); m != nil {
		side = html.UnescapeString(string(m[1]) + string(m[2]))
	}
	shadow, err := frame(side)
	if err != nil {
		return nil, false, err
	}
	var out bytes.Buffer
	out.Grow(len(page) + len(shadow) + 64)
	out.Write(page[:loc[1]])
	out.WriteString(`<template shadowrootmode="open">`)
	out.WriteString(shadow)
	out.WriteString(`</template>`)
	out.Write(page[loc[1]:])
	return out.Bytes(), true, nil
}
