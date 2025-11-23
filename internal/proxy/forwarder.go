package proxy

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"shadow-rtc-server/internal/protocol"
)

// Forwarder is an HTTP request forwarder
type Forwarder struct {
	upstreamURL  string
	client       *http.Client
	streamClient *http.Client // Dedicated client for streaming requests (no timeout)
	maxRetries   int
}

// NewForwarder creates a forwarder
func NewForwarder(upstreamURL string, timeout time.Duration) *Forwarder {
	return NewForwarderWithRetry(upstreamURL, timeout, 3)
}

// NewForwarderWithRetry creates a forwarder with retry support
func NewForwarderWithRetry(upstreamURL string, timeout time.Duration, maxRetries int) *Forwarder {
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
	}
	return &Forwarder{
		upstreamURL: strings.TrimSuffix(upstreamURL, "/"),
		client: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
		streamClient: &http.Client{
			Transport: transport, // Shared connection pool
			// No timeout for streaming requests
		},
		maxRetries: maxRetries,
	}
}

// Forward forwards normal HTTP requests (with retry)
func (f *Forwarder) Forward(req *protocol.HTTPRequest) (*protocol.HTTPResponse, error) {
	var lastErr error
	for attempt := 0; attempt <= f.maxRetries; attempt++ {
		if attempt > 0 {
			// Exponential backoff
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}

		resp, err := f.doForward(req)
		if err == nil {
			return resp, nil
		}
		lastErr = err

		// Only retry retryable errors (network errors)
		if !isRetryableError(err) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("max retries exceeded: %w", lastErr)
}

// doForward performs a single forward operation
func (f *Forwarder) doForward(req *protocol.HTTPRequest) (*protocol.HTTPResponse, error) {
	httpReq, err := f.buildRequest(req)
	if err != nil {
		return nil, err
	}

	resp, err := f.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("forward request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}

	headers := make(map[string]string)
	for k, v := range resp.Header {
		headers[k] = strings.Join(v, ", ")
	}

	return &protocol.HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    headers,
		Body:       body,
	}, nil
}

// isRetryableError determines if an error is retryable
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	// Network-related errors can be retried
	errStr := err.Error()
	return strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "connection reset") ||
		strings.Contains(errStr, "timeout") ||
		strings.Contains(errStr, "deadline exceeded") ||
		strings.Contains(errStr, "EOF")
}

// ForwardStream forwards streaming requests, returns a channel for reading response chunks
func (f *Forwarder) ForwardStream(req *protocol.HTTPRequest) (<-chan protocol.StreamChunk, error) {
	httpReq, err := f.buildRequest(req)
	if err != nil {
		return nil, err
	}

	// Use streaming-dedicated client (shared connection pool, no timeout)
	resp, err := f.streamClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("forward stream request: %w", err)
	}

	// Check response status
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		ch := make(chan protocol.StreamChunk, 1)
		ch <- protocol.StreamChunk{
			Data:  body,
			Done:  true,
			Error: fmt.Sprintf("upstream returned status %d", resp.StatusCode),
		}
		close(ch)
		return ch, nil
	}

	ch := make(chan protocol.StreamChunk, 100)

	go func() {
		defer resp.Body.Close()
		defer close(ch)

		reader := bufio.NewReader(resp.Body)

		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				if err != io.EOF {
					ch <- protocol.StreamChunk{
						Done:  true,
						Error: err.Error(),
					}
				} else {
					ch <- protocol.StreamChunk{Done: true}
				}
				return
			}

			// Handle SSE format: "data: {...}\n"
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}

			if bytes.HasPrefix(line, []byte("data: ")) {
				data := line[6:] // Remove "data: " prefix

				if string(data) == "[DONE]" {
					ch <- protocol.StreamChunk{Done: true}
					return
				}

				ch <- protocol.StreamChunk{Data: data}
			}
		}
	}()

	return ch, nil
}

// buildRequest builds an HTTP request
func (f *Forwarder) buildRequest(req *protocol.HTTPRequest) (*http.Request, error) {
	// Validate path to prevent path traversal attacks
	cleanPath := path.Clean(req.Path)
	if strings.Contains(cleanPath, "..") {
		return nil, fmt.Errorf("invalid path: path traversal detected")
	}
	if !strings.HasPrefix(cleanPath, "/") {
		cleanPath = "/" + cleanPath
	}

	url := f.upstreamURL + cleanPath

	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}

	httpReq, err := http.NewRequest(req.Method, url, body)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	for k, v := range req.Headers {
		// Skip hop-by-hop headers
		if isHopByHop(k) {
			continue
		}
		httpReq.Header.Set(k, v)
	}

	return httpReq, nil
}

// isHopByHop checks if a header is hop-by-hop
func isHopByHop(header string) bool {
	hopByHop := map[string]bool{
		"Connection":          true,
		"Keep-Alive":          true,
		"Proxy-Authenticate":  true,
		"Proxy-Authorization": true,
		"Te":                  true,
		"Trailers":            true,
		"Transfer-Encoding":   true,
		"Upgrade":             true,
	}
	return hopByHop[header]
}

// IsStreamRequest checks if a request is a streaming request
func IsStreamRequest(req *protocol.HTTPRequest) bool {
	// Check Accept header
	if req.Headers["Accept"] == "text/event-stream" {
		return true
	}

	// Check if it's chat completions with stream=true
	if strings.HasSuffix(req.Path, "/chat/completions") ||
		strings.HasSuffix(req.Path, "/completions") {
		if bytes.Contains(req.Body, []byte(`"stream":true`)) ||
			bytes.Contains(req.Body, []byte(`"stream": true`)) {
			return true
		}
	}

	return false
}


# Modified at 2026-01-28T07:42:41.451346

# Additional configuration added

# Modified at 2026-01-28T07:45:26.505595

# Modified at 2026-01-28T07:48:32.054015




# Additional configuration added

# Modified at 2026-01-28T07:48:32.202226

# Modified at 2026-01-28T07:48:32.262960
