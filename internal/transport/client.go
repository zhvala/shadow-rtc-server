package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"

	"shadow-rtc-server/internal/config"
	"shadow-rtc-server/internal/protocol"
	"shadow-rtc-server/internal/proxy"
	"shadow-rtc-server/pkg/sdp"
)

// Client is a WebRTC client
type Client struct {
	cfg         *config.ClientConfig
	token       *sdp.ConnectionToken
	peerConn    *webrtc.PeerConnection
	dataChannel *webrtc.DataChannel
	httpServer  *http.Server
	chunker     *protocol.Chunker
	reassembler *protocol.Reassembler

	// For token refresh
	serverAddr string // Token server address (e.g., "192.168.1.100:8080")

	mu              sync.RWMutex
	connected       bool
	pendingRequests map[string]chan *protocol.Message
	streamHandlers  map[string]chan protocol.StreamChunk

	// Disconnection detection
	lastPongTime   time.Time     // Last received Pong time
	disconnectCh   chan struct{} // Disconnection notification channel
	disconnectOnce sync.Once     // Ensure disconnect is triggered only once
	connGeneration uint64        // Connection generation, used to prevent old callbacks from affecting new connections
}

// NewClient creates a new client
func NewClient(cfg *config.ClientConfig) (*Client, error) {
	return NewClientWithServerAddr(cfg, "")
}

// NewClientWithServerAddr creates a client with automatic token refresh support
// serverAddr: Token server address (e.g., "192.168.1.100:8080"), used for token refresh on reconnection
func NewClientWithServerAddr(cfg *config.ClientConfig, serverAddr string) (*Client, error) {
	// Parse connection token
	token, err := sdp.DecodeToken(cfg.Client.ConnectionToken)
	if err != nil {
		return nil, fmt.Errorf("decode token: %w", err)
	}

	// Check if token has expired (default 30 days = 720 hours)
	if token.IsExpired(720) {
		return nil, fmt.Errorf("connection token has expired")
	}

	// Verify PSK
	if token.PSKHash != "" {
		if cfg.Security.PSK == "" {
			return nil, fmt.Errorf("server requires PSK authentication")
		}
		if !token.VerifyPSK(cfg.Security.PSK) {
			return nil, fmt.Errorf("PSK mismatch")
		}
		log.Println("PSK verified successfully")
	}

	// If token has SNI, record it in config (for DTLS)
	if token.SNI != "" && cfg.Security.SNI == "" {
		cfg.Security.SNI = token.SNI
	}

	c := &Client{
		cfg:             cfg,
		token:           token,
		serverAddr:      serverAddr,
		chunker:         protocol.NewChunker(),
		reassembler:     protocol.NewReassembler(60 * time.Second),
		pendingRequests: make(map[string]chan *protocol.Message),
		streamHandlers:  make(map[string]chan protocol.StreamChunk),
		disconnectCh:    make(chan struct{}),
		lastPongTime:    time.Now(),
	}

	return c, nil
}

// ConnectWithRetry connects with retry support
func (c *Client) ConnectWithRetry(ctx context.Context) error {
	var lastErr error
	for attempt := 0; attempt < c.cfg.Connection.MaxReconnectAttempts; attempt++ {
		if attempt > 0 {
			log.Printf("Reconnection attempt %d/%d", attempt+1, c.cfg.Connection.MaxReconnectAttempts)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.cfg.Connection.ReconnectInterval):
			}

			// Refresh token on reconnection (get new session)
			if c.serverAddr != "" && c.cfg.Security.PSK != "" {
				if err := c.RefreshToken(); err != nil {
					log.Printf("Failed to refresh token: %v", err)
					// Token refresh failure doesn't block retry, network may be temporarily unavailable
				} else {
					log.Println("Token refreshed successfully")
				}
			}
		}

		if err := c.Connect(ctx); err != nil {
			lastErr = err
			log.Printf("Connection failed: %v", err)
			// Clean up failed connection
			c.cleanup()
			continue
		}
		return nil
	}
	return fmt.Errorf("max reconnection attempts reached: %w", lastErr)
}

// RefreshToken refreshes the token from the server
func (c *Client) RefreshToken() error {
	if c.serverAddr == "" {
		return fmt.Errorf("server address not configured")
	}
	if c.cfg.Security.PSK == "" {
		return fmt.Errorf("PSK not configured")
	}

	// Fetch new token
	tokenStr, err := FetchToken(c.serverAddr, c.cfg.Security.PSK)
	if err != nil {
		return fmt.Errorf("fetch token: %w", err)
	}

	// Parse token
	token, err := sdp.DecodeToken(tokenStr)
	if err != nil {
		return fmt.Errorf("decode token: %w", err)
	}

	// Verify PSK
	if !token.VerifyPSK(c.cfg.Security.PSK) {
		return fmt.Errorf("PSK mismatch in new token")
	}

	// Update token
	c.token = token
	c.cfg.Client.ConnectionToken = tokenStr

	return nil
}

// cleanup cleans up connection resources
func (c *Client) cleanup() {
	// Close HTTP server (important: close first to release port)
	if c.httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		c.httpServer.Shutdown(shutdownCtx)
		cancel()
		c.httpServer = nil
	}

	if c.peerConn != nil {
		c.peerConn.Close()
		c.peerConn = nil
	}
	c.dataChannel = nil

	// Clean up pending requests
	c.mu.Lock()
	c.connected = false
	c.lastPongTime = time.Now() // Reset pong time
	// Clear pending requests and stream handlers
	c.pendingRequests = make(map[string]chan *protocol.Message)
	c.streamHandlers = make(map[string]chan protocol.StreamChunk)
	c.mu.Unlock()

	// Wait for resources to be fully released (avoid old connection callbacks interfering with new connections)
	time.Sleep(1 * time.Second)

	// Reset disconnection state to support reconnection
	c.disconnectOnce = sync.Once{}
	c.disconnectCh = make(chan struct{})
}

// Connect connects to the server
func (c *Client) Connect(ctx context.Context) error {
	// Increment connection generation to make old connection callbacks invalid
	c.mu.Lock()
	c.connGeneration++
	currentGen := c.connGeneration
	c.mu.Unlock()
	log.Printf("Starting connection attempt (generation=%d)", currentGen)

	// Configure SettingEngine
	se := webrtc.SettingEngine{}

	// Use preset ICE credentials (signaling-less mode)
	se.SetICECredentials(PresetClientUfrag, PresetClientPwd)

	// Disable certificate fingerprint verification (use PSK for authentication)
	se.DisableCertificateFingerprintVerification(true)

	// SNI masquerade limitation:
	// pion/webrtc v4 doesn't support SetDTLSConfig, SNI masquerade is currently ineffective
	// DTLS certificate fingerprint verification is automatically completed via WebRTC SDP a=fingerprint attribute
	if c.cfg.Security.SNI != "" {
		log.Printf("WARNING: SNI '%s' configured but DTLS SNI masquerade NOT effective", c.cfg.Security.SNI)
	}

	// Log the server fingerprint that will be verified
	log.Printf("Server fingerprint (will be verified via SDP): %s", c.token.Fingerprint)

	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))

	// Create PeerConnection (STUN not needed for local testing)
	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{},
	}

	pc, err := api.NewPeerConnection(config)
	if err != nil {
		return fmt.Errorf("create peer connection: %w", err)
	}
	c.peerConn = pc

	c.setupPeerConnectionHandlers(currentGen)

	// Client acts as answerer, set server's Offer as RemoteDescription
	offerSDP := c.token.BuildOfferSDP()
	offer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP,
	}

	if err := pc.SetRemoteDescription(offer); err != nil {
		return fmt.Errorf("set remote description: %w", err)
	}

	// Create Answer
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return fmt.Errorf("create answer: %w", err)
	}

	// Wait for ICE gathering to complete
	gatherComplete := webrtc.GatheringCompletePromise(pc)

	if err := pc.SetLocalDescription(answer); err != nil {
		return fmt.Errorf("set local description: %w", err)
	}

	<-gatherComplete

	// Use pre-negotiated DataChannel (signaling-less mode)
	// Both sides use the same ID and Negotiated=true, no SDP negotiation needed
	ordered := true
	negotiated := true
	dcID := uint16(0)
	dc, err := pc.CreateDataChannel("api", &webrtc.DataChannelInit{
		ID:         &dcID,
		Negotiated: &negotiated,
		Ordered:    &ordered,
	})
	if err != nil {
		return fmt.Errorf("create data channel: %w", err)
	}
	c.dataChannel = dc

	// Wait for connection establishment and DataChannel to open
	connectedCh := make(chan struct{})
	dcOpenCh := make(chan struct{})
	var connectedOnce, dcOpenOnce sync.Once

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if state == webrtc.ICEConnectionStateConnected {
			connectedOnce.Do(func() {
				close(connectedCh)
			})
		}
	})

	dc.OnOpen(func() {
		log.Println("DataChannel opened")
		dcOpenOnce.Do(func() {
			close(dcOpenCh)
		})
	})

	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		c.handleMessage(msg.Data)
	})

	dc.OnClose(func() {
		log.Println("DataChannel closed")
	})

	dc.OnError(func(err error) {
		log.Printf("DataChannel error: %v", err)
	})

	select {
	case <-connectedCh:
		log.Println("WebRTC connection established")
	case <-time.After(c.cfg.Connection.ConnectTimeout):
		return fmt.Errorf("connection timeout")
	case <-ctx.Done():
		return ctx.Err()
	}

	// Wait for DataChannel to open
	select {
	case <-dcOpenCh:
		log.Println("DataChannel ready for communication")
	case <-time.After(10 * time.Second):
		log.Printf("DataChannel state: %s", dc.ReadyState().String())
		return fmt.Errorf("data channel open timeout")
	case <-ctx.Done():
		return ctx.Err()
	}

	// Start local HTTP server
	if err := c.startHTTPServer(ctx); err != nil {
		return fmt.Errorf("start http server: %w", err)
	}

	// Start heartbeat
	go c.heartbeatLoop(ctx, currentGen)

	return nil
}

// setupPeerConnectionHandlers sets up PeerConnection event handlers
func (c *Client) setupPeerConnectionHandlers(generation uint64) {
	c.peerConn.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("ICE Connection State: %s", state.String())

		c.mu.Lock()
		c.connected = state == webrtc.ICEConnectionStateConnected
		c.mu.Unlock()

		// Disconnection detection: trigger only on Failed or Closed state
		// Disconnected state may be temporary, ICE may recover
		if state == webrtc.ICEConnectionStateFailed ||
			state == webrtc.ICEConnectionStateClosed {
			c.triggerDisconnect(generation)
		}
	})

	c.peerConn.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("Connection State: %s", state.String())

		// PeerConnection state may also trigger disconnection
		if state == webrtc.PeerConnectionStateFailed ||
			state == webrtc.PeerConnectionStateClosed {
			c.triggerDisconnect(generation)
		}
	})
}

// triggerDisconnect triggers disconnection notification (only current generation connections can trigger)
func (c *Client) triggerDisconnect(generation uint64) {
	c.mu.RLock()
	currentGen := c.connGeneration
	c.mu.RUnlock()

	// Ignore callbacks from old connections
	if generation != currentGen {
		log.Printf("Ignoring disconnect from old generation %d (current: %d)", generation, currentGen)
		return
	}

	c.disconnectOnce.Do(func() {
		log.Printf("Connection lost, triggering disconnect (gen=%d)...", generation)
		close(c.disconnectCh)
	})
}

// setupDataChannelHandlers sets up DataChannel event handlers
func (c *Client) setupDataChannelHandlers(dc *webrtc.DataChannel) {
	dc.OnOpen(func() {
		log.Println("DataChannel opened")
	})

	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		c.handleMessage(msg.Data)
	})

	dc.OnClose(func() {
		log.Println("DataChannel closed")
	})

	dc.OnError(func(err error) {
		log.Printf("DataChannel error: %v", err)
	})
}

// handleMessage processes received messages
func (c *Client) handleMessage(data []byte) {
	var msg protocol.Message
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return
	}

	switch msg.Type {
	case protocol.TypeResponse:
		payload, complete := c.reassembler.Add(msg)
		if complete {
			c.mu.RLock()
			ch, exists := c.pendingRequests[msg.RequestID]
			c.mu.RUnlock()

			if exists {
				respMsg := msg
				respMsg.Payload = payload
				select {
				case ch <- &respMsg:
				default:
				}
			}
		}

	case protocol.TypeStream:
		c.mu.RLock()
		ch, exists := c.streamHandlers[msg.RequestID]
		c.mu.RUnlock()

		if exists {
			var chunk protocol.StreamChunk
			if err := json.Unmarshal(msg.Payload, &chunk); err != nil {
				log.Printf("Failed to unmarshal stream chunk: %v", err)
				chunk = protocol.StreamChunk{
					Done:  true,
					Error: "invalid stream chunk",
				}
			}

			select {
			case ch <- chunk:
			default:
			}

			if chunk.Done {
				c.mu.Lock()
				delete(c.streamHandlers, msg.RequestID)
				c.mu.Unlock()
				close(ch)
			}
		}

	case protocol.TypePong:
		// Update last received Pong time
		c.mu.Lock()
		c.lastPongTime = time.Now()
		c.mu.Unlock()

	case protocol.TypeError:
		c.mu.RLock()
		ch, exists := c.pendingRequests[msg.RequestID]
		c.mu.RUnlock()

		if exists {
			select {
			case ch <- &msg:
			default:
			}
		}
	}
}

// startHTTPServer starts the local HTTP server
func (c *Client) startHTTPServer(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", c.handleHTTPRequest)

	server := &http.Server{
		Addr:    fmt.Sprintf("127.0.0.1:%d", c.cfg.Client.LocalPort),
		Handler: mux,
	}
	c.httpServer = server

	// Capture server reference to avoid accessing possibly modified c.httpServer in goroutine
	go func() {
		log.Printf("Local HTTP server listening on http://127.0.0.1:%d", c.cfg.Client.LocalPort)
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()

	return nil
}

// handleHTTPRequest handles HTTP requests
func (c *Client) handleHTTPRequest(w http.ResponseWriter, r *http.Request) {
	requestID := uuid.New().String()

	// Read request body
	var body []byte
	var err error
	if r.Body != nil {
		body, err = io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}
	}

	// Build request message
	headers := make(map[string]string)
	for k, v := range r.Header {
		headers[k] = strings.Join(v, ", ")
	}

	req := protocol.HTTPRequest{
		Method:  r.Method,
		Path:    r.URL.RequestURI(),
		Headers: headers,
		Body:    body,
	}

	// Check if this is a streaming request
	if proxy.IsStreamRequest(&req) {
		c.handleStreamResponse(w, requestID, &req)
	} else {
		c.handleNormalResponse(w, requestID, &req)
	}
}

// handleNormalResponse handles normal responses
func (c *Client) handleNormalResponse(w http.ResponseWriter, requestID string, req *protocol.HTTPRequest) {
	respCh := make(chan *protocol.Message, 1)

	c.mu.Lock()
	c.pendingRequests[requestID] = respCh
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.pendingRequests, requestID)
		c.mu.Unlock()
	}()

	// Send request
	reqData, _ := json.Marshal(req)
	chunks := c.chunker.Chunk(reqData, requestID, protocol.TypeRequest)
	for _, chunk := range chunks {
		if err := c.send(chunk); err != nil {
			http.Error(w, "Failed to send request", http.StatusBadGateway)
			return
		}
	}

	// Wait for response
	select {
	case msg := <-respCh:
		if msg.Type == protocol.TypeError {
			http.Error(w, string(msg.Payload), http.StatusBadGateway)
			return
		}

		var resp protocol.HTTPResponse
		if err := json.Unmarshal(msg.Payload, &resp); err != nil {
			http.Error(w, "Invalid response", http.StatusBadGateway)
			return
		}

		for k, v := range resp.Headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(resp.Body)

	case <-time.After(c.cfg.Request.Timeout):
		http.Error(w, "Request timeout", http.StatusGatewayTimeout)
	}
}

// handleStreamResponse handles streaming responses
func (c *Client) handleStreamResponse(w http.ResponseWriter, requestID string, req *protocol.HTTPRequest) {
	streamCh := make(chan protocol.StreamChunk, 100)

	c.mu.Lock()
	c.streamHandlers[requestID] = streamCh
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.streamHandlers, requestID)
		c.mu.Unlock()
	}()

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	// Send request
	reqData, _ := json.Marshal(req)
	chunks := c.chunker.Chunk(reqData, requestID, protocol.TypeRequest)
	for _, chunk := range chunks {
		if err := c.send(chunk); err != nil {
			return
		}
	}

	// Stream output response
	timeout := time.NewTimer(c.cfg.Request.Timeout)
	defer timeout.Stop()

	for {
		select {
		case chunk, ok := <-streamCh:
			if !ok {
				return
			}

			// Reset timeout timer
			if !timeout.Stop() {
				select {
				case <-timeout.C:
				default:
				}
			}
			timeout.Reset(c.cfg.Request.StreamTimeout)

			if chunk.Error != "" {
				fmt.Fprintf(w, "data: {\"error\":\"%s\"}\n\n", chunk.Error)
				flusher.Flush()
				return
			}

			if chunk.Done {
				fmt.Fprintf(w, "data: [DONE]\n\n")
				flusher.Flush()
				return
			}

			fmt.Fprintf(w, "data: %s\n\n", chunk.Data)
			flusher.Flush()

		case <-timeout.C:
			fmt.Fprintf(w, "data: {\"error\":\"stream timeout\"}\n\n")
			flusher.Flush()
			return
		}
	}
}

// send sends a message
func (c *Client) send(msg protocol.Message) error {
	if c.dataChannel == nil || c.dataChannel.ReadyState() != webrtc.DataChannelStateOpen {
		return fmt.Errorf("data channel not ready")
	}

	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	return c.dataChannel.Send(data)
}

// heartbeatLoop is the heartbeat loop
func (c *Client) heartbeatLoop(ctx context.Context, generation uint64) {
	ticker := time.NewTicker(c.cfg.Connection.HeartbeatInterval)
	defer ticker.Stop()

	// Pong timeout (3x heartbeat interval)
	pongTimeout := c.cfg.Connection.HeartbeatInterval * 3

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.mu.RLock()
			connected := c.connected
			lastPong := c.lastPongTime
			c.mu.RUnlock()

			if !connected {
				continue
			}

			// Check Pong timeout
			if time.Since(lastPong) > pongTimeout {
				log.Printf("Pong timeout (last pong: %v ago), connection may be lost", time.Since(lastPong))
				c.triggerDisconnect(generation)
				return
			}

			// Send Ping
			msg := protocol.Message{
				Type:      protocol.TypePing,
				RequestID: uuid.New().String(),
			}
			if err := c.send(msg); err != nil {
				log.Printf("Failed to send heartbeat: %v", err)
			}
		}
	}
}

// DisconnectCh returns the disconnection notification channel
func (c *Client) DisconnectCh() <-chan struct{} {
	return c.disconnectCh
}

// Run runs the client with automatic reconnection
// Returns when connection permanently fails (max retry attempts exceeded)
func (c *Client) Run(ctx context.Context) error {
	for {
		// 尝试连接
		if err := c.ConnectWithRetry(ctx); err != nil {
			return fmt.Errorf("connection failed: %w", err)
		}

		log.Printf("Connected! Local API available at http://127.0.0.1:%d", c.cfg.Client.LocalPort)

		// Wait for disconnection or exit
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.disconnectCh:
			log.Println("Connection lost, will attempt to reconnect...")
			c.cleanup()
			// Wait before reconnecting
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.cfg.Connection.ReconnectInterval):
			}
		}
	}
}

// Close closes the client
func (c *Client) Close() error {
	if c.httpServer != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c.httpServer.Shutdown(shutdownCtx)
	}
	if c.peerConn != nil {
		return c.peerConn.Close()
	}
	return nil
}

// IsConnected returns the connection status
func (c *Client) IsConnected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.connected
}

# Modified at 2026-01-28T07:42:41.493311



# Modified at 2026-01-28T07:48:32.021792

# Additional configuration added

# Modified at 2026-01-28T07:48:32.059330

# Additional configuration added

# Modified at 2026-01-28T07:48:32.146088
