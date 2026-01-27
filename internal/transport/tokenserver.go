package transport

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"shadow-rtc-server/pkg/crypto"
)

// TokenServer is an HTTP service for token distribution
type TokenServer struct {
	sessionManager *SessionManager
	psk            string
	httpServer     *http.Server
	listenAddr     string
	listener       net.Listener // External listener (optional)
}

// NewTokenServer creates a new Token service
func NewTokenServer(sessionManager *SessionManager, psk string, listenIP string, port int) *TokenServer {
	return &TokenServer{
		sessionManager: sessionManager,
		psk:            psk,
		listenAddr:     fmt.Sprintf("%s:%d", listenIP, port),
	}
}

// NewTokenServerWithListener creates a Token service with external listener
func NewTokenServerWithListener(sessionManager *SessionManager, psk string, listener net.Listener) *TokenServer {
	return &TokenServer{
		sessionManager: sessionManager,
		psk:            psk,
		listener:       listener,
		listenAddr:     listener.Addr().String(),
	}
}

// Start starts the Token HTTP service
func (ts *TokenServer) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", ts.handleToken)

	ts.httpServer = &http.Server{
		Addr:         ts.listenAddr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	log.Printf("Token server listening on http://%s/token", ts.listenAddr)

	go func() {
		var err error
		if ts.listener != nil {
			// Use external listener
			err = ts.httpServer.Serve(ts.listener)
		} else {
			// Self-listen
			err = ts.httpServer.ListenAndServe()
		}
		if err != http.ErrServerClosed {
			log.Printf("Token server error: %v", err)
		}
	}()

	return nil
}

// handleToken handles /token requests
func (ts *TokenServer) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Get authentication headers
	timestampStr := r.Header.Get("X-Timestamp")
	signature := r.Header.Get("X-Signature")

	if timestampStr == "" || signature == "" {
		http.Error(w, "Missing authentication headers", http.StatusUnauthorized)
		return
	}

	// Parse timestamp
	timestamp, err := strconv.ParseInt(timestampStr, 10, 64)
	if err != nil {
		http.Error(w, "Invalid timestamp", http.StatusBadRequest)
		return
	}

	// Validate timestamp window
	if !crypto.ValidateTimestamp(timestamp) {
		http.Error(w, "Timestamp expired", http.StatusUnauthorized)
		return
	}

	// Verify signature
	if !crypto.VerifySignature(timestamp, signature, ts.psk) {
		http.Error(w, "Invalid signature", http.StatusUnauthorized)
		return
	}

	// Create new session (each client gets its own PeerConnection)
	session, err := ts.sessionManager.CreateSession()
	if err != nil {
		log.Printf("Failed to create session: %v", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	// Generate Token
	token, err := session.GenerateToken()
	if err != nil {
		log.Printf("Failed to generate token: %v", err)
		ts.sessionManager.RemoveSession(session.ID())
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	log.Printf("Created session %s for new client (total sessions: %d)", session.ID(), ts.sessionManager.SessionCount())

	// Encrypt Token
	encrypted, err := crypto.Encrypt([]byte(token), ts.psk)
	if err != nil {
		log.Printf("Failed to encrypt token: %v", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	// Return encrypted Token
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(encrypted))
}

// Close closes the service
func (ts *TokenServer) Close() error {
	if ts.httpServer != nil {
		return ts.httpServer.Close()
	}
	return nil
}
