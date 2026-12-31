package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// Remote is the provider store of a disposable profile, on loopback.
type Remote struct{ URL string }

var remote = &http.Client{
	Transport:     &http.Transport{MaxIdleConnsPerHost: 2 * readsAtOnce},
	Timeout:       5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (r Remote) send(ctx context.Context, path string, args ...string) (string, error) {
	body, err := json.Marshal(args)
	if err != nil {
		return "", ErrUnknown
	}
	req, err := http.NewRequestWithContext(ctx, "POST", r.URL+path, bytes.NewReader(body))
	if err != nil {
		return "", ErrUnknown
	}
	res, err := remote.Do(req)
	if err != nil {
		return "", ErrUnknown
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxBytes+1))
	if err != nil || res.StatusCode != 200 || len(data) > MaxBytes {
		return "", ErrUnknown
	}
	return string(data), nil
}

func (r Remote) Get(ctx context.Context, key string) (string, error) {
	return r.send(ctx, "/lookup", key, "")
}

func (r Remote) Create(ctx context.Context, key, value string) (string, error) {
	kept, err := r.send(ctx, "/record", key, value)
	if err == nil && kept == "" {
		return "", ErrUnknown
	}
	return kept, err
}
