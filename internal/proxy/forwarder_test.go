package proxy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shadow-rtc-server/internal/protocol"
)

func TestBuildRequest_PathTraversal(t *testing.T) {
	forwarder := NewForwarder("http://example.com", 5*time.Second)

	tests := []struct {
		name         string
		path         string
		expectedPath string // Expected cleaned path in URL
		shouldError  bool
	}{
		{
			name:         "path traversal normalized to root",
			path:         "/../../../etc/passwd",
			expectedPath: "/etc/passwd", // path.Clean normalizes this
			shouldError:  false,         // Normalized path is safe
		},
		{
			name:         "path traversal in middle normalized",
			path:         "/api/../../../etc/passwd",
			expectedPath: "/etc/passwd",
			shouldError:  false,
		},
		{
			name:         "partial traversal normalized",
			path:         "/api/v1/../../../secret",
			expectedPath: "/secret",
			shouldError:  false,
		},
		{
			name:         "normal path unchanged",
			path:         "/v1/models",
			expectedPath: "/v1/models",
			shouldError:  false,
		},
		{
			name:         "path with query string",
			path:         "/v1/chat/completions?stream=true",
			expectedPath: "/v1/chat/completions?stream=true",
			shouldError:  false,
		},
		{
			name:         "root path",
			path:         "/",
			expectedPath: "/",
			shouldError:  false,
		},
		{
			name:         "empty path becomes dot",
			path:         "",
			expectedPath: "/.", // path.Clean("") returns "."
			shouldError:  false,
		},
		{
			name:         "path without leading slash gets one",
			path:         "api/v1/models",
			expectedPath: "/api/v1/models",
			shouldError:  false,
		},
		{
			name:         "path with double slashes normalized",
			path:         "//v1//models",
			expectedPath: "/v1/models",
			shouldError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &protocol.HTTPRequest{
				Method:  "GET",
				Path:    tt.path,
				Headers: map[string]string{},
			}

			httpReq, err := forwarder.buildRequest(req)

			if tt.shouldError {
				if err == nil {
					t.Error("Expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if httpReq == nil {
					t.Error("Expected non-nil request")
				} else {
					// Verify the path was normalized correctly
					expectedURL := "http://example.com" + tt.expectedPath
					if httpReq.URL.String() != expectedURL {
						t.Errorf("URL = %q, want %q", httpReq.URL.String(), expectedURL)
					}
				}
			}
		})
	}
}

func TestBuildRequest_NormalPath(t *testing.T) {
	forwarder := NewForwarder("http://api.example.com", 5*time.Second)

	req := &protocol.HTTPRequest{
		Method:  "POST",
		Path:    "/v1/chat/completions",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    []byte(`{"model": "gpt-4"}`),
	}

	httpReq, err := forwarder.buildRequest(req)
	if err != nil {
		t.Fatalf("buildRequest() error: %v", err)
	}

	if httpReq.Method != "POST" {
		t.Errorf("Method = %q, want %q", httpReq.Method, "POST")
	}
	if httpReq.URL.String() != "http://api.example.com/v1/chat/completions" {
		t.Errorf("URL = %q, want %q", httpReq.URL.String(), "http://api.example.com/v1/chat/completions")
	}
	if httpReq.Header.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q, want %q", httpReq.Header.Get("Content-Type"), "application/json")
	}
}

func TestIsHopByHop(t *testing.T) {
	hopByHopHeaders := []string{
		"Connection",
		"Keep-Alive",
		"Proxy-Authenticate",
		"Proxy-Authorization",
		"Te",
		"Trailers",
		"Transfer-Encoding",
		"Upgrade",
	}

	for _, header := range hopByHopHeaders {
		t.Run(header, func(t *testing.T) {
			if !isHopByHop(header) {
				t.Errorf("isHopByHop(%q) = false, want true", header)
			}
		})
	}

	nonHopByHopHeaders := []string{
		"Content-Type",
		"Authorization",
		"Accept",
		"User-Agent",
		"X-Custom-Header",
	}

	for _, header := range nonHopByHopHeaders {
		t.Run(header, func(t *testing.T) {
			if isHopByHop(header) {
				t.Errorf("isHopByHop(%q) = true, want false", header)
			}
		})
	}
}

func TestIsStreamRequest(t *testing.T) {
	tests := []struct {
		name     string
		req      *protocol.HTTPRequest
		expected bool
	}{
		{
			name: "SSE Accept header",
			req: &protocol.HTTPRequest{
				Path:    "/v1/completions",
				Headers: map[string]string{"Accept": "text/event-stream"},
			},
			expected: true,
		},
		{
			name: "chat completions with stream true",
			req: &protocol.HTTPRequest{
				Path:    "/v1/chat/completions",
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    []byte(`{"model": "gpt-4", "stream":true}`),
			},
			expected: true,
		},
		{
			name: "chat completions with stream true (with space)",
			req: &protocol.HTTPRequest{
				Path:    "/v1/chat/completions",
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    []byte(`{"model": "gpt-4", "stream": true}`),
			},
			expected: true,
		},
		{
			name: "completions with stream true",
			req: &protocol.HTTPRequest{
				Path:    "/v1/completions",
				Headers: map[string]string{},
				Body:    []byte(`{"stream":true}`),
			},
			expected: true,
		},
		{
			name: "chat completions without stream",
			req: &protocol.HTTPRequest{
				Path:    "/v1/chat/completions",
				Headers: map[string]string{},
				Body:    []byte(`{"model": "gpt-4"}`),
			},
			expected: false,
		},
		{
			name: "chat completions with stream false",
			req: &protocol.HTTPRequest{
				Path:    "/v1/chat/completions",
				Headers: map[string]string{},
				Body:    []byte(`{"model": "gpt-4", "stream":false}`),
			},
			expected: false,
		},
		{
			name: "non-completions endpoint",
			req: &protocol.HTTPRequest{
				Path:    "/v1/models",
				Headers: map[string]string{},
				Body:    nil,
			},
			expected: false,
		},
		{
			name: "empty request",
			req: &protocol.HTTPRequest{
				Path:    "/",
				Headers: map[string]string{},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsStreamRequest(tt.req)
			if result != tt.expected {
				t.Errorf("IsStreamRequest() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestIsRetryableError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected bool
	}{
		{
			name:     "nil error",
			err:      nil,
			expected: false,
		},
		{
			name:     "connection refused",
			err:      fmt.Errorf("dial tcp: connection refused"),
			expected: true,
		},
		{
			name:     "connection reset",
			err:      fmt.Errorf("read: connection reset by peer"),
			expected: true,
		},
		{
			name:     "timeout error",
			err:      fmt.Errorf("request timeout"),
			expected: true,
		},
		{
			name:     "deadline exceeded",
			err:      fmt.Errorf("context deadline exceeded"),
			expected: true,
		},
		{
			name:     "EOF error",
			err:      fmt.Errorf("unexpected EOF"),
			expected: true,
		},
		{
			name:     "generic error",
			err:      fmt.Errorf("some other error"),
			expected: false,
		},
		{
			name:     "invalid URL",
			err:      fmt.Errorf("invalid URL"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isRetryableError(tt.err)
			if result != tt.expected {
				t.Errorf("isRetryableError(%v) = %v, want %v", tt.err, result, tt.expected)
			}
		})
	}
}

func TestForwarder_Integration(t *testing.T) {
	// Create a test server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"path":   r.URL.Path,
			"method": r.Method,
		}

		// Echo back body for POST requests
		if r.Method == "POST" {
			body, _ := io.ReadAll(r.Body)
			response["body"] = string(body)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()

	forwarder := NewForwarder(server.URL, 5*time.Second)

	t.Run("GET request", func(t *testing.T) {
		req := &protocol.HTTPRequest{
			Method:  "GET",
			Path:    "/v1/models",
			Headers: map[string]string{},
		}

		resp, err := forwarder.Forward(req)
		if err != nil {
			t.Fatalf("Forward() error: %v", err)
		}

		if resp.StatusCode != 200 {
			t.Errorf("StatusCode = %d, want 200", resp.StatusCode)
		}

		var body map[string]interface{}
		if err := json.Unmarshal(resp.Body, &body); err != nil {
			t.Fatalf("Failed to unmarshal response: %v", err)
		}

		if body["path"] != "/v1/models" {
			t.Errorf("path = %v, want /v1/models", body["path"])
		}
		if body["method"] != "GET" {
			t.Errorf("method = %v, want GET", body["method"])
		}
	})

	t.Run("POST request", func(t *testing.T) {
		req := &protocol.HTTPRequest{
			Method:  "POST",
			Path:    "/v1/chat/completions",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    []byte(`{"message": "hello"}`),
		}

		resp, err := forwarder.Forward(req)
		if err != nil {
			t.Fatalf("Forward() error: %v", err)
		}

		if resp.StatusCode != 200 {
			t.Errorf("StatusCode = %d, want 200", resp.StatusCode)
		}

		var body map[string]interface{}
		if err := json.Unmarshal(resp.Body, &body); err != nil {
			t.Fatalf("Failed to unmarshal response: %v", err)
		}

		if body["body"] != `{"message": "hello"}` {
			t.Errorf("body = %v, want %v", body["body"], `{"message": "hello"}`)
		}
	})
}

func TestForwarder_UpstreamError(t *testing.T) {
	// Create a server that returns errors
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer server.Close()

	forwarder := NewForwarder(server.URL, 5*time.Second)

	req := &protocol.HTTPRequest{
		Method:  "GET",
		Path:    "/error",
		Headers: map[string]string{},
	}

	resp, err := forwarder.Forward(req)
	if err != nil {
		t.Fatalf("Forward() error: %v", err)
	}

	if resp.StatusCode != 500 {
		t.Errorf("StatusCode = %d, want 500", resp.StatusCode)
	}
}

func TestForwarder_HopByHopHeadersFiltered(t *testing.T) {
	var receivedHeaders http.Header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	forwarder := NewForwarder(server.URL, 5*time.Second)

	req := &protocol.HTTPRequest{
		Method: "GET",
		Path:   "/test",
		Headers: map[string]string{
			"Connection":       "keep-alive",
			"Keep-Alive":       "timeout=5",
			"Content-Type":     "application/json",
			"X-Custom-Header":  "value",
			"Transfer-Encoding": "chunked",
		},
	}

	_, err := forwarder.Forward(req)
	if err != nil {
		t.Fatalf("Forward() error: %v", err)
	}

	// Verify hop-by-hop headers are filtered
	if receivedHeaders.Get("Connection") != "" {
		t.Error("Connection header should be filtered")
	}
	if receivedHeaders.Get("Keep-Alive") != "" {
		t.Error("Keep-Alive header should be filtered")
	}
	if receivedHeaders.Get("Transfer-Encoding") != "" {
		t.Error("Transfer-Encoding header should be filtered")
	}

	// Verify non hop-by-hop headers are preserved
	if receivedHeaders.Get("Content-Type") != "application/json" {
		t.Error("Content-Type header should be preserved")
	}
	if receivedHeaders.Get("X-Custom-Header") != "value" {
		t.Error("X-Custom-Header should be preserved")
	}
}

func TestForwarder_StreamResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		flusher, _ := w.(http.Flusher)

		// Send SSE events
		fmt.Fprintf(w, "data: {\"chunk\": 1}\n\n")
		flusher.Flush()
		fmt.Fprintf(w, "data: {\"chunk\": 2}\n\n")
		flusher.Flush()
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	forwarder := NewForwarder(server.URL, 5*time.Second)

	req := &protocol.HTTPRequest{
		Method:  "POST",
		Path:    "/v1/chat/completions",
		Headers: map[string]string{"Accept": "text/event-stream"},
		Body:    []byte(`{"stream": true}`),
	}

	streamCh, err := forwarder.ForwardStream(req)
	if err != nil {
		t.Fatalf("ForwardStream() error: %v", err)
	}

	var chunks []protocol.StreamChunk
	for chunk := range streamCh {
		chunks = append(chunks, chunk)
	}

	// Should have 3 chunks: 2 data + 1 done
	if len(chunks) != 3 {
		t.Fatalf("Expected 3 chunks, got %d", len(chunks))
	}

	// Last chunk should be done
	if !chunks[len(chunks)-1].Done {
		t.Error("Last chunk should have Done=true")
	}
}

func TestNewForwarderWithRetry(t *testing.T) {
	forwarder := NewForwarderWithRetry("http://example.com", 10*time.Second, 5)

	if forwarder.upstreamURL != "http://example.com" {
		t.Errorf("upstreamURL = %q, want %q", forwarder.upstreamURL, "http://example.com")
	}
	if forwarder.maxRetries != 5 {
		t.Errorf("maxRetries = %d, want %d", forwarder.maxRetries, 5)
	}
	if forwarder.client == nil {
		t.Error("client should not be nil")
	}
	if forwarder.streamClient == nil {
		t.Error("streamClient should not be nil")
	}
}

func TestForwarder_UpstreamURLTrailingSlash(t *testing.T) {
	forwarder := NewForwarder("http://example.com/", 5*time.Second)

	if forwarder.upstreamURL != "http://example.com" {
		t.Errorf("upstreamURL = %q, want trailing slash removed", forwarder.upstreamURL)
	}
}
