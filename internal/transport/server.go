package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"regexp"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"

	"shadow-rtc-server/internal/config"
	"shadow-rtc-server/internal/protocol"
	"shadow-rtc-server/internal/proxy"
	"shadow-rtc-server/pkg/sdp"
)

// rateLimiter is a simple token bucket rate limiter
type rateLimiter struct {
	mu       sync.Mutex
	tokens   int
	maxBurst int
	rate     int           // Tokens recovered per second
	lastTime time.Time
}

func newRateLimiter(requestsPerSec, burstSize int) *rateLimiter {
	return &rateLimiter{
		tokens:   burstSize,
		maxBurst: burstSize,
		rate:     requestsPerSec,
		lastTime: time.Now(),
	}
}

func (r *rateLimiter) Allow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(r.lastTime)
	r.lastTime = now

	// Refill tokens
	r.tokens += int(elapsed.Seconds() * float64(r.rate))
	if r.tokens > r.maxBurst {
		r.tokens = r.maxBurst
	}

	if r.tokens <= 0 {
		return false
	}

	r.tokens--
	return true
}

// Server is a WebRTC server
type Server struct {
	cfg         *config.ServerConfig
	peerConn    *webrtc.PeerConnection
	dataChannel *webrtc.DataChannel
	forwarder   *proxy.Forwarder
	chunker     *protocol.Chunker
	reassembler *protocol.Reassembler
	rateLimiter *rateLimiter

	mu           sync.RWMutex
	connected    bool
	lastActivity time.Time

	// Information used to generate tokens
	iceUfrag    string
	icePwd      string
	fingerprint string

	// External TCP listener (for MuxListener scenarios)
	externalTCPListener net.Listener

	// Save listeners for reuse when recreating PeerConnection
	udpListener *net.UDPConn
	tcpListener net.Listener
	udpMux      ice.UDPMux
	tcpMux      ice.TCPMux
}

// ServerOption is a server configuration option
type ServerOption func(*Server)

// WithTCPListener sets an external TCP listener
func WithTCPListener(listener net.Listener) ServerOption {
	return func(s *Server) {
		s.externalTCPListener = listener
	}
}

// NewServer creates a server
func NewServer(cfg *config.ServerConfig, opts ...ServerOption) (*Server, error) {
	forwarder := proxy.NewForwarderWithRetry(cfg.Upstream.URL, cfg.Upstream.Timeout, cfg.Upstream.MaxRetries)

	s := &Server{
		cfg:         cfg,
		forwarder:   forwarder,
		chunker:     protocol.NewChunker(),
		reassembler: protocol.NewReassembler(30 * time.Second),
	}

	// Apply options
	for _, opt := range opts {
		opt(s)
	}

	// Initialize rate limiter
	if cfg.RateLimit.Enabled {
		s.rateLimiter = newRateLimiter(cfg.RateLimit.RequestsPerSec, cfg.RateLimit.BurstSize)
		log.Printf("Rate limiter enabled: %d req/s, burst %d", cfg.RateLimit.RequestsPerSec, cfg.RateLimit.BurstSize)
	}

	if err := s.createPeerConnection(); err != nil {
		return nil, err
	}

	return s, nil
}

// Preset client ICE credentials (for signaling-less WebRTC)
const (
	PresetClientUfrag = "shadowrtcclient1"
	PresetClientPwd   = "shadowrtcclientpwd12345678"
)

// createPeerConnection creates a WebRTC PeerConnection
func (s *Server) createPeerConnection() error {
	se := webrtc.SettingEngine{}

	// Use ICE-Lite mode
	se.SetLite(true)

	// Set NAT 1:1 mapping
	se.SetNAT1To1IPs([]string{s.cfg.Server.PublicIP}, webrtc.ICECandidateTypeHost)

	// Disable certificate fingerprint verification (for signaling-less mode)
	se.DisableCertificateFingerprintVerification(true)

	// SNI Masquerade Limitation Note:
	// pion/webrtc v4 does not support SetDTLSConfig, cannot set ServerName in DTLS ClientHello
	// Therefore, SNI masquerade is currently ineffective and traffic will not be masqueraded as the specified service (e.g., Zoom)
	// For SNI masquerade, consider using a frontend proxy (e.g., stunkel, nginx stream)
	if s.cfg.Security.SNI != "" && s.udpListener == nil {
		log.Printf("WARNING: SNI '%s' stored in token but DTLS SNI masquerade NOT effective", s.cfg.Security.SNI)
	}

	// Set UDP port (only listen on first creation, then reuse)
	if s.cfg.Server.SinglePort {
		if s.udpListener == nil {
			listenAddr := &net.UDPAddr{
				IP:   net.ParseIP(s.cfg.Server.ListenIP),
				Port: s.cfg.Server.Port,
			}
			udpListener, err := net.ListenUDP("udp", listenAddr)
			if err != nil {
				return fmt.Errorf("listen UDP on %s:%d: %w", s.cfg.Server.ListenIP, s.cfg.Server.Port, err)
			}
			log.Printf("Listening on UDP %s:%d", s.cfg.Server.ListenIP, s.cfg.Server.Port)
			s.udpListener = udpListener
			s.udpMux = webrtc.NewICEUDPMux(nil, udpListener)
		}
		se.SetICEUDPMux(s.udpMux)
	} else {
		se.SetEphemeralUDPPortRange(
			uint16(s.cfg.Server.UDPPortMin),
			uint16(s.cfg.Server.UDPPortMax),
		)
	}

	// Set TCP port (optional, for UDP fallback, only listen on first creation)
	if s.cfg.Server.TCPPort > 0 {
		if s.tcpMux == nil {
			var tcpListener net.Listener
			if s.externalTCPListener != nil {
				// Use external listener (from MuxListener)
				tcpListener = s.externalTCPListener
				log.Printf("Using external TCP listener for ICE (port %d)", s.cfg.Server.TCPPort)
			} else {
				// Self-create listener
				tcpAddr := &net.TCPAddr{
					IP:   net.ParseIP(s.cfg.Server.ListenIP),
					Port: s.cfg.Server.TCPPort,
				}
				var err error
				tcpListener, err = net.ListenTCP("tcp", tcpAddr)
				if err != nil {
					return fmt.Errorf("listen TCP on %s:%d: %w", s.cfg.Server.ListenIP, s.cfg.Server.TCPPort, err)
				}
				log.Printf("Listening on TCP %s:%d (ICE fallback)", s.cfg.Server.ListenIP, s.cfg.Server.TCPPort)
			}
			s.tcpListener = tcpListener
			s.tcpMux = ice.NewTCPMuxDefault(ice.TCPMuxParams{
				Listener:       tcpListener,
				ReadBufferSize: 8 * 1024 * 1024, // 8MB buffer
			})
		}
		se.SetICETCPMux(s.tcpMux)
	}

	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))

	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{}, // ICE-Lite doesn't need STUN
	}

	pc, err := api.NewPeerConnection(config)
	if err != nil {
		return fmt.Errorf("create peer connection: %w", err)
	}

	s.peerConn = pc
	s.setupHandlers()

	return nil
}

// setupHandlers sets up event handlers
func (s *Server) setupHandlers() {
	s.peerConn.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("ICE Connection State: %s", state.String())

		s.mu.Lock()
		s.connected = state == webrtc.ICEConnectionStateConnected
		s.mu.Unlock()

		// Rebuild PeerConnection when connection is disconnected or failed
		if state == webrtc.ICEConnectionStateFailed ||
			state == webrtc.ICEConnectionStateClosed {
			go s.handleDisconnect()
		}
	})

	s.peerConn.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("PeerConnection State: %s", state.String())
	})

	s.peerConn.OnDataChannel(func(dc *webrtc.DataChannel) {
		log.Printf("DataChannel '%s' opened", dc.Label())

		s.mu.Lock()
		s.dataChannel = dc
		s.mu.Unlock()

		dc.OnOpen(func() {
			log.Println("DataChannel ready for communication")
		})

		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleMessage(msg.Data)
		})

		dc.OnClose(func() {
			log.Println("DataChannel closed")
		})
	})
}

// handleMessage processes received messages
func (s *Server) handleMessage(data []byte) {
	var msg protocol.Message
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return
	}

	// Rate limit check (heartbeat messages are not limited)
	if s.rateLimiter != nil && msg.Type != protocol.TypePing {
		if !s.rateLimiter.Allow() {
			log.Printf("Rate limit exceeded for request %s", msg.RequestID)
			s.sendError(msg.RequestID, "rate limit exceeded")
			return
		}
	}

	s.mu.Lock()
	s.lastActivity = time.Now()
	s.mu.Unlock()

	switch msg.Type {
	case protocol.TypeRequest:
		payload, complete := s.reassembler.Add(msg)
		if !complete {
			return
		}
		go s.handleRequest(msg.RequestID, payload)

	case protocol.TypePing:
		s.sendPong(msg.RequestID)
	}
}

// handleRequest handles HTTP requests
func (s *Server) handleRequest(requestID string, payload []byte) {
	var req protocol.HTTPRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(requestID, fmt.Sprintf("invalid request: %v", err))
		return
	}

	log.Printf("Request: %s %s", req.Method, req.Path)

	if proxy.IsStreamRequest(&req) {
		s.handleStreamRequest(requestID, &req)
	} else {
		s.handleNormalRequest(requestID, &req)
	}
}

// handleNormalRequest handles normal requests
func (s *Server) handleNormalRequest(requestID string, req *protocol.HTTPRequest) {
	resp, err := s.forwarder.Forward(req)
	if err != nil {
		s.sendError(requestID, err.Error())
		return
	}

	respData, err := json.Marshal(resp)
	if err != nil {
		s.sendError(requestID, fmt.Sprintf("marshal response: %v", err))
		return
	}
	chunks := s.chunker.Chunk(respData, requestID, protocol.TypeResponse)

	for _, chunk := range chunks {
		if err := s.send(chunk); err != nil {
			log.Printf("Failed to send response chunk: %v", err)
			return
		}
	}
}

// handleStreamRequest handles streaming requests
func (s *Server) handleStreamRequest(requestID string, req *protocol.HTTPRequest) {
	streamCh, err := s.forwarder.ForwardStream(req)
	if err != nil {
		s.sendError(requestID, err.Error())
		return
	}

	for chunk := range streamCh {
		chunkData, _ := json.Marshal(chunk)
		msg := protocol.Message{
			Type:      protocol.TypeStream,
			RequestID: requestID,
			Final:     chunk.Done,
			Payload:   chunkData,
		}
		if err := s.send(msg); err != nil {
			log.Printf("Failed to send stream chunk: %v", err)
			return
		}
	}
}

// send sends a message
func (s *Server) send(msg protocol.Message) error {
	s.mu.RLock()
	dc := s.dataChannel
	s.mu.RUnlock()

	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return fmt.Errorf("data channel not ready")
	}

	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	return dc.Send(data)
}

// sendPong sends a heartbeat response
func (s *Server) sendPong(requestID string) {
	msg := protocol.Message{
		Type:      protocol.TypePong,
		RequestID: requestID,
	}
	s.send(msg)
}

// sendError sends an error message
func (s *Server) sendError(requestID string, errMsg string) {
	msg := protocol.Message{
		Type:      protocol.TypeError,
		RequestID: requestID,
		Payload:   []byte(errMsg),
	}
	s.send(msg)
}

// handleDisconnect handles disconnection and recreates PeerConnection
func (s *Server) handleDisconnect() {
	log.Println("Connection lost, recreating PeerConnection for new connections...")

	s.mu.Lock()
	s.connected = false
	s.dataChannel = nil
	s.mu.Unlock()

	// Close old PeerConnection
	if s.peerConn != nil {
		s.peerConn.Close()
	}

	// Recreate PeerConnection
	if err := s.createPeerConnection(); err != nil {
		log.Printf("Failed to recreate PeerConnection: %v", err)
		return
	}

	// Reinitialize DataChannel and SDP
	if err := s.initializeConnection(); err != nil {
		log.Printf("Failed to reinitialize connection: %v", err)
		return
	}

	log.Println("PeerConnection recreated, ready for new client connection")
}

// initializeConnection initializes connection (create DataChannel and set SDP)
func (s *Server) initializeConnection() error {
	// Use pre-negotiated DataChannel
	ordered := true
	negotiated := true
	dcID := uint16(0)
	dc, err := s.peerConn.CreateDataChannel("api", &webrtc.DataChannelInit{
		ID:         &dcID,
		Negotiated: &negotiated,
		Ordered:    &ordered,
	})
	if err != nil {
		return fmt.Errorf("create data channel: %w", err)
	}

	s.mu.Lock()
	s.dataChannel = dc
	s.mu.Unlock()

	// Set DataChannel handlers
	dc.OnOpen(func() {
		log.Println("DataChannel ready for communication")
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		s.handleMessage(msg.Data)
	})
	dc.OnClose(func() {
		log.Println("DataChannel closed")
	})

	// Create Offer
	offer, err := s.peerConn.CreateOffer(nil)
	if err != nil {
		return fmt.Errorf("create offer: %w", err)
	}

	// Wait for ICE gathering to complete
	gatherComplete := webrtc.GatheringCompletePromise(s.peerConn)

	if err := s.peerConn.SetLocalDescription(offer); err != nil {
		return fmt.Errorf("set local description: %w", err)
	}

	<-gatherComplete

	// Extract SDP info for generating new Token
	s.extractSDPInfo()

	// Set simulated client Answer
	clientAnswer := s.buildClientAnswerSDP()
	answer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  clientAnswer,
	}

	if err := s.peerConn.SetRemoteDescription(answer); err != nil {
		return fmt.Errorf("set remote description: %w", err)
	}

	return nil
}

// Run starts the server
func (s *Server) Run(ctx context.Context) error {
	// Initialize connection (create DataChannel and set SDP)
	if err := s.initializeConnection(); err != nil {
		return err
	}

	// Start heartbeat detection
	go s.heartbeatLoop(ctx)

	log.Println("Server is ready, waiting for client connection...")

	<-ctx.Done()
	return nil
}

// buildClientAnswerSDP builds a simulated client Answer SDP
// Uses preset client credentials to implement signaling-less WebRTC connection
func (s *Server) buildClientAnswerSDP() string {
	// Note: setup:passive means client is passive, server needs to initiate DTLS
	// This is consistent with real client behavior when responding to ICE-Lite server
	return fmt.Sprintf(`v=0
o=- 0 0 IN IP4 0.0.0.0
s=-
t=0 0
a=group:BUNDLE 0
m=application 9 UDP/DTLS/SCTP webrtc-datachannel
c=IN IP4 0.0.0.0
a=ice-ufrag:%s
a=ice-pwd:%s
a=fingerprint:sha-256 00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00:00
a=setup:passive
a=mid:0
a=sctp-port:5000
a=max-message-size:262144
`, PresetClientUfrag, PresetClientPwd)
}

// extractSDPInfo extracts information from local SDP
func (s *Server) extractSDPInfo() {
	localDesc := s.peerConn.LocalDescription()
	if localDesc == nil {
		return
	}

	sdpStr := localDesc.SDP

	// Extract ice-ufrag
	ufragRe := regexp.MustCompile(`a=ice-ufrag:(\S+)`)
	if matches := ufragRe.FindStringSubmatch(sdpStr); len(matches) > 1 {
		s.iceUfrag = matches[1]
	}

	// Extract ice-pwd
	pwdRe := regexp.MustCompile(`a=ice-pwd:(\S+)`)
	if matches := pwdRe.FindStringSubmatch(sdpStr); len(matches) > 1 {
		s.icePwd = matches[1]
	}

	// Extract fingerprint
	fpRe := regexp.MustCompile(`a=fingerprint:sha-256 (\S+)`)
	if matches := fpRe.FindStringSubmatch(sdpStr); len(matches) > 1 {
		s.fingerprint = matches[1]
	}
}

// GenerateToken generates a connection Token
func (s *Server) GenerateToken() (string, error) {
	token := &sdp.ConnectionToken{
		Version:     1,
		ServerIP:    s.cfg.Server.PublicIP,
		UDPPort:     uint16(s.cfg.Server.Port),
		TCPPort:     uint16(s.cfg.Server.TCPPort), // TCP fallback 端口 (0 表示禁用)
		ICEUfrag:    s.iceUfrag,
		ICEPwd:      s.icePwd,
		Fingerprint: s.fingerprint,
		PSKHash:     sdp.HashPSK(s.cfg.Security.PSK),
		SNI:         s.cfg.Security.SNI,
		Timestamp:   time.Now().Unix(),
	}

	return token.Encode()
}

// GetLocalSDP gets local SDP (for debugging)
func (s *Server) GetLocalSDP() string {
	if s.peerConn.LocalDescription() != nil {
		return s.peerConn.LocalDescription().SDP
	}
	return ""
}

// SetRemoteDescription sets remote SDP
func (s *Server) SetRemoteDescription(sdpStr string) error {
	answer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  sdpStr,
	}
	return s.peerConn.SetRemoteDescription(answer)
}

// heartbeatLoop is the heartbeat detection loop
func (s *Server) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.Connection.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.RLock()
			lastAct := s.lastActivity
			s.mu.RUnlock()

			if time.Since(lastAct) > s.cfg.Connection.ConnectionTimeout {
				log.Println("Connection timeout, client may be disconnected")
			}
		}
	}
}

// Close closes the server
func (s *Server) Close() error {
	if s.peerConn != nil {
		return s.peerConn.Close()
	}
	return nil
}

# Modified at 2026-01-28T07:42:41.530939

# Additional configuration added


# Modified at 2026-01-28T07:45:26.649275




# Additional configuration added
