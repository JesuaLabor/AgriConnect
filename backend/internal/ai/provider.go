package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// NewProvider returns the adapter for a wire format. client must be the guarded client from netguard.
func NewProvider(kind, baseURL, key string, client *http.Client) (Provider, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch kind {
	case "anthropic":
		return &anthropic{base: base, key: key, c: client}, nil
	case "openai_compat":
		return &openAI{base: base, key: key, c: client}, nil
	case "gemini":
		return &gemini{base: base, key: key, c: client}, nil
	}
	return nil, fmt.Errorf("unknown provider %q", kind)
}

// doJSON sends a JSON request and returns the open response; a non-2xx status becomes a ProviderError and the body is
// discarded unread.
func doJSON(ctx context.Context, c *http.Client, method, url string, headers map[string]string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AgriConnect-Assistant")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, networkError(err)
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
		_ = res.Body.Close()
		return nil, statusError(res.StatusCode)
	}
	return res, nil
}

func decodeLimited(r io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(r, 4<<20)).Decode(v)
}

func schemaOrEmpty(s map[string]any) map[string]any {
	if s == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return s
}
