package slackbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const maxLedgerResponseBytes = 1 << 20

var (
	ErrCaseNotFound          = errors.New("repair case not found")
	ErrInvalidLedgerResponse = errors.New("invalid ledger response")
)

type LedgerClient struct {
	baseURL    *url.URL
	httpClient *http.Client
}

func NewLedgerClient(baseURL *url.URL, client *http.Client) (*LedgerClient, error) {
	if baseURL == nil || client == nil {
		return nil, errors.New("ledger URL and HTTP client are required")
	}
	validated, err := parseLedgerURL(baseURL.String())
	if err != nil {
		return nil, err
	}
	clonedURL := *validated
	clonedClient := *client
	clonedClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &LedgerClient{baseURL: &clonedURL, httpClient: &clonedClient}, nil
}

func (c *LedgerClient) Case(ctx context.Context, id string) (CaseSnapshot, error) {
	id, err := ParseCaseID(id)
	if err != nil {
		return CaseSnapshot{}, err
	}
	endpoint := *c.baseURL
	endpoint.Path = "/v1/cases/" + id
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return CaseSnapshot{}, fmt.Errorf("build ledger request: %w", err)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return CaseSnapshot{}, fmt.Errorf("ledger request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return CaseSnapshot{}, ErrCaseNotFound
	}
	if response.StatusCode != http.StatusOK {
		return CaseSnapshot{}, fmt.Errorf("%w: HTTP %d", ErrInvalidLedgerResponse, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxLedgerResponseBytes+1))
	if err != nil {
		return CaseSnapshot{}, fmt.Errorf("read ledger response: %w", err)
	}
	if len(body) > maxLedgerResponseBytes {
		return CaseSnapshot{}, fmt.Errorf("%w: response exceeds 1 MiB", ErrInvalidLedgerResponse)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	var item CaseSnapshot
	if err := decoder.Decode(&item); err != nil {
		return CaseSnapshot{}, fmt.Errorf("%w: decode JSON", ErrInvalidLedgerResponse)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return CaseSnapshot{}, fmt.Errorf("%w: multiple JSON values", ErrInvalidLedgerResponse)
	}
	if item.ID != id || item.Revision <= 0 {
		return CaseSnapshot{}, fmt.Errorf("%w: case identity or revision", ErrInvalidLedgerResponse)
	}
	return item, nil
}
