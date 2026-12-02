package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type HTTP struct {
	base   *url.URL
	token  string
	client *http.Client
}

type GatewayError struct{ Status int }

func (e *GatewayError) Error() string   { return fmt.Sprintf("judge gateway HTTP %d", e.Status) }
func (e *GatewayError) Retryable() bool { return e.Status == 408 || e.Status == 429 || e.Status >= 500 }

// NewHTTP accepts only a configured server URL and bearer secret. Redirects are
// denied so the credential and private test protocol cannot escape to a target
// supplied by a gateway response. Plain HTTP is limited to loopback test setups.
func NewHTTP(baseURL, token string, client *http.Client) (*HTTP, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Judge gateway URL")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || !(u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
			return nil, errors.New("Judge gateway requires HTTPS")
		}
	}
	if len(token) < 16 || strings.TrimSpace(token) != token {
		return nil, errors.New("Judge gateway bearer token must contain at least 16 characters")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	copy := *client
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if copy.Timeout <= 0 || copy.Timeout > 30*time.Second {
		copy.Timeout = 15 * time.Second
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	return &HTTP{base: u, token: token, client: &copy}, nil
}

func (h *HTTP) Submit(ctx context.Context, spec ExecutionSpec) (string, error) {
	var response struct {
		Token string `json:"token"`
	}
	if err := h.do(ctx, http.MethodPost, "/v1/executions", spec, &response); err != nil {
		return "", err
	}
	if len(response.Token) < 8 || len(response.Token) > 256 || !safeToken(response.Token) {
		return "", errors.New("invalid Judge execution token")
	}
	return response.Token, nil
}

func (h *HTTP) Status(ctx context.Context, token string) (Result, error) {
	if len(token) < 8 || len(token) > 256 || !safeToken(token) {
		return Result{}, errors.New("invalid Judge execution token")
	}
	var result Result
	err := h.do(ctx, http.MethodGet, "/v1/executions/"+token, nil, &result)
	return result, err
}

func safeToken(token string) bool {
	for _, c := range token {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (h *HTTP) do(ctx context.Context, method, path string, body any, out any) error {
	ctx, span := otel.Tracer("careerlab/judge-client").Start(ctx, "judge.gateway."+strings.ToLower(method), trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	u := *h.base
	u.Path += path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	req.Header.Set("Content-Type", "application/json")
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	if spec, ok := body.(ExecutionSpec); ok {
		req.Header.Set("Idempotency-Key", spec.IdempotencyKey)
	}
	response, err := h.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// Never put gateway response bodies (which can contain code, hidden inputs
		// or compiler logs) into application errors/logs.
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return &GatewayError{Status: response.StatusCode}
	}
	data, err = io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil {
		return err
	}
	if len(data) > 64<<10 {
		return errors.New("Judge response exceeds size limit")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("invalid Judge response JSON")
	}
	return nil
}
