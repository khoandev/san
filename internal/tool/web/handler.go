package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/genai-io/san/internal/resource"
)

const (
	// maxResponseSize caps the body one fetch keeps.
	maxResponseSize = 5 * 1024 * 1024 // 5MB
	// maxFetchedLines caps the markdown handed to the model.
	maxFetchedLines = 2000
	httpTimeout     = 30 * time.Second
)

// FetchHandler is the router's http(s) capability. It owns no state: each call
// builds a transport, fetches once, and returns the markdown document.
type FetchHandler struct{}

func (h *FetchHandler) Schemes() []string { return []string{"http", "https"} }
func (h *FetchHandler) Describe() string  { return "fetch a web page as markdown" }
func (h *FetchHandler) Policy() resource.Policy {
	return resource.Policy{Write: resource.AccessDeny}
}

func (h *FetchHandler) Read(ctx context.Context, t resource.Target, _ resource.ReadOptions) (*resource.Document, error) {
	urlStr := t.Raw

	transport := fetchTransport()
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   httpTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("redirect to non-HTTP scheme %q blocked", req.URL.Scheme)
			}
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	req.Header.Set("User-Agent", "San/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	// Read body with size limit
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	sizeTruncated := len(body) > maxResponseSize
	if sizeTruncated {
		body = body[:maxResponseSize]
	}

	content := string(body)
	if strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		converter := md.NewConverter("", true, nil)
		if markdown, err := converter.ConvertString(content); err == nil {
			content = markdown
		}
	}

	truncated := sizeTruncated
	lines := strings.Split(content, "\n")
	if len(lines) > maxFetchedLines {
		lines = lines[:maxFetchedLines]
		content = strings.Join(lines, "\n")
		truncated = true
	}

	return &resource.Document{
		Path:       urlStr,
		Text:       content,
		Size:       int64(len(body)),
		Truncated:  truncated,
		StatusCode: resp.StatusCode,
	}, nil
}

func init() {
	resource.Register(&FetchHandler{})
}
