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

// Session represents a client session
type Session struct {
	id          string
	peerConn    *webrtc.PeerConnection
	dataChannel *webrtc.DataChannel
	chunker     *protocol.Chunker
	reassembler *protocol.Reassembler
	forwarder   *proxy.Forwarder
	rateLimiter *rateLimiter

	// ICE credentials
	iceUfrag    string
	icePwd      string
	fingerprint string

	// State
	mu           sync.RWMutex
	connected    bool
	lastActivity time.Time
	createdAt    time.Time // Creation time, used for idle timeout detection
	closed       bool

	// Configuration
	cfg *config.ServerConfig

	// Callbacks
	onClose func(sessionID string)
}

// SessionManager manages multiple client sessions
type SessionManager struct {
	cfg         *config.ServerConfig
	forwarder   *proxy.Forwarder
	rateLimiter *rateLimiter

	// Session management
	mu       sync.RWMutex
	sessions map[string]*Session
	nextID   int

	// Shared listeners
	udpListener *net.UDPConn
	tcpListener net.Listener
	udpMux      ice.UDPMux
	tcpMux      ice.TCPMux

	// External TCP listener (for MuxListener scenarios)
	externalTCPListener net.Listener

	// Cleanup control
	ctx    context.Context
	cancel context.CancelFunc
}

// NewSessionManager creates a session manager
func NewSessionManager(cfg *config.ServerConfig, opts ...ServerOption) (*SessionManager, error) {
	forwarder := proxy.NewForwarderWithRetry(cfg.Upstream.URL, cfg.Upstream.Timeout, cfg.Upstream.MaxRetries)

	ctx, cancel := context.WithCancel(context.Background())
	sm := &SessionManager{
		cfg:       cfg,
		forwarder: forwarder,
		sessions:  make(map[string]*Session),
		ctx:       ctx,
		cancel:    cancel,
	}

	// Apply options (reuse ServerOption)
	tempServer := &Server{}
	for _, opt := range opts {
		opt(tempServer)
	}
	sm.externalTCPListener = tempServer.externalTCPListener

	// Initialize rate limiter
	if cfg.RateLimit.Enabled {
		sm.rateLimiter = newRateLimiter(cfg.RateLimit.RequestsPerSec, cfg.RateLimit.BurstSize)
		log.Printf("Rate limiter enabled: %d req/s, burst %d", cfg.RateLimit.RequestsPerSec, cfg.RateLimit.BurstSize)
	}

	// Initialize shared listeners
	if err := sm.initializeListeners(); err != nil {
		cancel()
		return nil, err
	}

	// Start idle session cleanup
	go sm.cleanupIdleSessions()

	return sm, nil
}

// initializeListeners initializes shared UDP/TCP listeners
func (sm *SessionManager) initializeListeners() error {
	// UDP listener
	if sm.cfg.Server.SinglePort {
		listenAddr := &net.UDPAddr{
			IP:   net.ParseIP(sm.cfg.Server.ListenIP),
			Port: sm.cfg.Server.Port,
		}
		udpListener, err := net.ListenUDP("udp", listenAddr)
		if err != nil {
			return fmt.Errorf("listen UDP on %s:%d: %w", sm.cfg.Server.ListenIP, sm.cfg.Server.Port, err)
		}
		log.Printf("Listening on UDP %s:%d", sm.cfg.Server.ListenIP, sm.cfg.Server.Port)
		sm.udpListener = udpListener
		sm.udpMux = webrtc.NewICEUDPMux(nil, udpListener)
	}

	// TCP listener
	if sm.cfg.Server.TCPPort > 0 {
		var tcpListener net.Listener
		if sm.externalTCPListener != nil {
			tcpListener = sm.externalTCPListener
			log.Printf("Using external TCP listener for ICE (port %d)", sm.cfg.Server.TCPPort)
		} else {
			tcpAddr := &net.TCPAddr{
				IP:   net.ParseIP(sm.cfg.Server.ListenIP),
				Port: sm.cfg.Server.TCPPort,
			}
			var err error
			tcpListener, err = net.ListenTCP("tcp", tcpAddr)
			if err != nil {
				return fmt.Errorf("listen TCP on %s:%d: %w", sm.cfg.Server.ListenIP, sm.cfg.Server.TCPPort, err)
			}
			log.Printf("Listening on TCP %s:%d (ICE fallback)", sm.cfg.Server.ListenIP, sm.cfg.Server.TCPPort)
		}
		sm.tcpListener = tcpListener
		sm.tcpMux = ice.NewTCPMuxDefault(ice.TCPMuxParams{
			Listener:       tcpListener,
			ReadBufferSize: 8 * 1024 * 1024,
		})
	}

	return nil
}

// cleanupIdleSessions periodically cleans up idle sessions
func (sm *SessionManager) cleanupIdleSessions() {
	// Idle session timeout: clean up if not connected within 60 seconds after token acquisition
	idleTimeout := 60 * time.Second
	// Inactive timeout: clean up after 2 minutes of no activity after connection (client heartbeat interval is 30 seconds, 4 missed heartbeats)
	inactiveTimeout := 2 * time.Minute

	ticker := time.NewTicker(15 * time.Second) // More frequent checks
	defer ticker.Stop()

	for {
		select {
		case <-sm.ctx.Done():
			return
		case <-ticker.C:
			sm.cleanupStaleSessions(idleTimeout, inactiveTimeout)
		}
	}
}

// cleanupStaleSessions cleans up expired sessions
func (sm *SessionManager) cleanupStaleSessions(idleTimeout, inactiveTimeout time.Duration) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	now := time.Now()
	var toRemove []string

	for id, session := range sm.sessions {
		session.mu.RLock()
		connected := session.connected
		lastActivity := session.lastActivity
		createdAt := session.createdAt
		closed := session.closed
		session.mu.RUnlock()

		if closed {
			toRemove = append(toRemove, id)
			continue
		}

		// Never connected and timed out
		if !connected && lastActivity.IsZero() && now.Sub(createdAt) > idleTimeout {
			log.Printf("[%s] Session idle timeout (never connected), removing", id)
			toRemove = append(toRemove, id)
			continue
		}

		// Connected but inactive for a long time
		if connected && !lastActivity.IsZero() && now.Sub(lastActivity) > inactiveTimeout {
			log.Printf("[%s] Session inactive timeout, removing", id)
			toRemove = append(toRemove, id)
			continue
		}
	}

	for _, id := range toRemove {
		if session, ok := sm.sessions[id]; ok {
			session.Close()
			delete(sm.sessions, id)
		}
	}

	if len(toRemove) > 0 {
		log.Printf("Cleaned up %d stale sessions (remaining: %d)", len(toRemove), len(sm.sessions))
	}
}

// CreateSession creates a new client session
func (sm *SessionManager) CreateSession() (*Session, error) {
	sm.mu.Lock()
	sm.nextID++
	sessionID := fmt.Sprintf("session-%d-%d", time.Now().Unix(), sm.nextID)
	sm.mu.Unlock()

	session := &Session{
		id:          sessionID,
		chunker:     protocol.NewChunker(),
		reassembler: protocol.NewReassembler(30 * time.Second),
		forwarder:   sm.forwarder,
		rateLimiter: sm.rateLimiter,
		cfg:         sm.cfg,
		createdAt:   time.Now(),
		onClose: func(sid string) {
			sm.RemoveSession(sid)
		},
	}

	// Create PeerConnection
	if err := session.createPeerConnection(sm); err != nil {
		return nil, err
	}

	// Initialize connection
	if err := session.initializeConnection(); err != nil {
		session.Close()
		return nil, err
	}

	// Register session
	sm.mu.Lock()
	sm.sessions[sessionID] = session
	sm.mu.Unlock()

	log.Printf("Created new session: %s (total sessions: %d)", sessionID, len(sm.sessions))

	return session, nil
}

// RemoveSession removes a session
func (sm *SessionManager) RemoveSession(sessionID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if session, ok := sm.sessions[sessionID]; ok {
		session.Close()
		delete(sm.sessions, sessionID)
		log.Printf("Removed session: %s (remaining sessions: %d)", sessionID, len(sm.sessions))
	}
}

// GetSession retrieves a session
func (sm *SessionManager) GetSession(sessionID string) *Session {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.sessions[sessionID]
}

// SessionCount returns the current number of sessions
func (sm *SessionManager) SessionCount() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return len(sm.sessions)
}

// Close closes the session manager
func (sm *SessionManager) Close() error {
	// Stop cleanup goroutine
	sm.cancel()

	sm.mu.Lock()
	defer sm.mu.Unlock()

	for _, session := range sm.sessions {
		session.Close()
	}
	sm.sessions = make(map[string]*Session)

	if sm.udpListener != nil {
		sm.udpListener.Close()
	}
	if sm.tcpListener != nil && sm.externalTCPListener == nil {
		sm.tcpListener.Close()
	}

	return nil
}

// --- Session Methods ---

// createPeerConnection creates a PeerConnection
func (s *Session) createPeerConnection(sm *SessionManager) error {
	se := webrtc.SettingEngine{}

	// Use ICE-Lite mode
	se.SetLite(true)

	// Set NAT 1:1 mapping
	se.SetNAT1To1IPs([]string{s.cfg.Server.PublicIP}, webrtc.ICECandidateTypeHost)

	// Disable certificate fingerprint verification
	se.DisableCertificateFingerprintVerification(true)

	// Use shared UDP mux
	if sm.udpMux != nil {
		se.SetICEUDPMux(sm.udpMux)
	} else {
		se.SetEphemeralUDPPortRange(
			uint16(s.cfg.Server.UDPPortMin),
			uint16(s.cfg.Server.UDPPortMax),
		)
	}

	// Use shared TCP mux
	if sm.tcpMux != nil {
		se.SetICETCPMux(sm.tcpMux)
	}

	api := webrtc.NewAPI(webrtc.WithSettingEngine(se))

	config := webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{},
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
func (s *Session) setupHandlers() {
	s.peerConn.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("[%s] ICE Connection State: %s", s.id, state.String())

		s.mu.Lock()
		s.connected = state == webrtc.ICEConnectionStateConnected
		s.mu.Unlock()

		// Close session when connection is disconnected or failed
		if state == webrtc.ICEConnectionStateFailed ||
			state == webrtc.ICEConnectionStateClosed {
			go s.handleDisconnect()
		}
	})

	s.peerConn.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("[%s] PeerConnection State: %s", s.id, state.String())
	})

	s.peerConn.OnDataChannel(func(dc *webrtc.DataChannel) {
		log.Printf("[%s] DataChannel '%s' opened", s.id, dc.Label())

		s.mu.Lock()
		s.dataChannel = dc
		s.mu.Unlock()

		dc.OnOpen(func() {
			log.Printf("[%s] DataChannel ready for communication", s.id)
		})

		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			s.handleMessage(msg.Data)
		})

		dc.OnClose(func() {
			log.Printf("[%s] DataChannel closed", s.id)
		})
	})
}

// initializeConnection initializes the connection
func (s *Session) initializeConnection() error {
	// Create pre-negotiated DataChannel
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
		log.Printf("[%s] DataChannel ready for communication", s.id)
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		s.handleMessage(msg.Data)
	})
	dc.OnClose(func() {
		log.Printf("[%s] DataChannel closed", s.id)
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

	// Extract SDP info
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

// extractSDPInfo extracts information from local SDP
func (s *Session) extractSDPInfo() {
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

// buildClientAnswerSDP builds a simulated client Answer SDP
func (s *Session) buildClientAnswerSDP() string {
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

// GenerateToken generates a connection Token
func (s *Session) GenerateToken() (string, error) {
	token := &sdp.ConnectionToken{
		Version:     1,
		ServerIP:    s.cfg.Server.PublicIP,
		UDPPort:     uint16(s.cfg.Server.Port),
		TCPPort:     uint16(s.cfg.Server.TCPPort),
		ICEUfrag:    s.iceUfrag,
		ICEPwd:      s.icePwd,
		Fingerprint: s.fingerprint,
		PSKHash:     sdp.HashPSK(s.cfg.Security.PSK),
		SNI:         s.cfg.Security.SNI,
		Timestamp:   time.Now().Unix(),
	}

	return token.Encode()
}

// handleMessage processes received messages
func (s *Session) handleMessage(data []byte) {
	var msg protocol.Message
	if err := json.Unmarshal(data, &msg); err != nil {
		log.Printf("[%s] Failed to unmarshal message: %v", s.id, err)
		return
	}

	// Rate limit check
	if s.rateLimiter != nil && msg.Type != protocol.TypePing {
		if !s.rateLimiter.Allow() {
			log.Printf("[%s] Rate limit exceeded for request %s", s.id, msg.RequestID)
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
func (s *Session) handleRequest(requestID string, payload []byte) {
	var req protocol.HTTPRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(requestID, fmt.Sprintf("invalid request: %v", err))
		return
	}

	log.Printf("[%s] Request: %s %s", s.id, req.Method, req.Path)

	if proxy.IsStreamRequest(&req) {
		s.handleStreamRequest(requestID, &req)
	} else {
		s.handleNormalRequest(requestID, &req)
	}
}

// handleNormalRequest handles normal requests
func (s *Session) handleNormalRequest(requestID string, req *protocol.HTTPRequest) {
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
			log.Printf("[%s] Failed to send response chunk: %v", s.id, err)
			return
		}
	}
}

// handleStreamRequest handles streaming requests
func (s *Session) handleStreamRequest(requestID string, req *protocol.HTTPRequest) {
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
			log.Printf("[%s] Failed to send stream chunk: %v", s.id, err)
			return
		}
	}
}

// send sends a message
func (s *Session) send(msg protocol.Message) error {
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
func (s *Session) sendPong(requestID string) {
	msg := protocol.Message{
		Type:      protocol.TypePong,
		RequestID: requestID,
	}
	s.send(msg)
}

// sendError sends an error message
func (s *Session) sendError(requestID string, errMsg string) {
	msg := protocol.Message{
		Type:      protocol.TypeError,
		RequestID: requestID,
		Payload:   []byte(errMsg),
	}
	s.send(msg)
}

// handleDisconnect handles disconnection
func (s *Session) handleDisconnect() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()

	log.Printf("[%s] Session disconnected", s.id)

	if s.onClose != nil {
		s.onClose(s.id)
	}
}

// Close closes the session
func (s *Session) Close() error {
	s.mu.Lock()
	s.closed = true
	s.connected = false
	s.dataChannel = nil
	s.mu.Unlock()

	if s.peerConn != nil {
		return s.peerConn.Close()
	}
	return nil
}

// ID returns the session ID
func (s *Session) ID() string {
	return s.id
}

// IsConnected returns the connection status
func (s *Session) IsConnected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.connected
}

# Additional configuration added

# Modified at 2026-01-28T07:42:41.456469

# Modified at 2026-01-28T07:42:41.482331

# Modified at 2026-01-28T07:45:26.516676

# Modified at 2026-01-28T07:45:26.550016




