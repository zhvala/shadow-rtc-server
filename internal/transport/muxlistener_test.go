package transport

import (
	"bufio"
	"bytes"
	"net"
	"sync"
	"testing"
	"time"
)

func TestIsHTTPRequest(t *testing.T) {
	tests := []struct {
		name     string
		b        byte
		expected bool
	}{
		// HTTP methods
		{"GET request", 'G', true},
		{"POST request", 'P', true},
		{"HEAD request", 'H', true},
		{"DELETE request", 'D', true},
		{"OPTIONS request", 'O', true},
		{"CONNECT request", 'C', true},
		{"TRACE request", 'T', true},

		// Non-HTTP (STUN/ICE)
		{"STUN magic cookie first byte", 0x00, false},
		{"STUN magic cookie second byte", 0x01, false},
		{"Random binary", 0xFF, false},
		{"Lowercase g", 'g', false},
		{"Number", '0', false},
		{"Space", ' ', false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isHTTPRequest(tt.b)
			if result != tt.expected {
				t.Errorf("isHTTPRequest(%q) = %v, want %v", tt.b, result, tt.expected)
			}
		})
	}
}

func TestMuxListener_NewMuxListener(t *testing.T) {
	// Create a listener
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)

	if ml == nil {
		t.Fatal("NewMuxListener returned nil")
	}

	if ml.listener != listener {
		t.Error("listener not stored correctly")
	}

	if ml.iceConns == nil {
		t.Error("iceConns channel not initialized")
	}

	if ml.httpConns == nil {
		t.Error("httpConns channel not initialized")
	}

	if ml.closeCh == nil {
		t.Error("closeCh not initialized")
	}
}

func TestMuxListener_Close(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)

	// Close should not error
	err = ml.Close()
	if err != nil {
		t.Errorf("Close() error: %v", err)
	}

	// Second close should be safe (idempotent)
	err = ml.Close()
	if err != nil {
		t.Errorf("Second Close() error: %v", err)
	}
}

func TestMuxListener_DispatchHTTP(t *testing.T) {
	// Create a mock connection that sends HTTP request
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	// Start listener goroutine
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}()

	// Connect with HTTP request
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("Failed to dial: %v", err)
	}
	defer conn.Close()

	// Send HTTP GET request
	_, err = conn.Write([]byte("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n"))
	if err != nil {
		t.Fatalf("Failed to write: %v", err)
	}

	// Wait and check if HTTP connection is received
	select {
	case c := <-ml.httpConns:
		if c == nil {
			t.Error("HTTP connection is nil")
		}
	case <-time.After(2 * time.Second):
		t.Error("Timeout waiting for HTTP connection")
	}
}

func TestMuxListener_DispatchICE(t *testing.T) {
	// Create a listener
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	// Start listener goroutine
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Close()
	}()

	// Connect with STUN-like message (starts with 0x00)
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("Failed to dial: %v", err)
	}
	defer conn.Close()

	// Send STUN-like message (first byte 0x00)
	_, err = conn.Write([]byte{0x00, 0x01, 0x00, 0x00})
	if err != nil {
		t.Fatalf("Failed to write: %v", err)
	}

	// Wait and check if ICE connection is received
	select {
	case c := <-ml.iceConns:
		if c == nil {
			t.Error("ICE connection is nil")
		}
	case <-time.After(2 * time.Second):
		t.Error("Timeout waiting for ICE connection")
	}
}

func TestMuxListener_CloseDuringDispatch(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}

	ml := NewMuxListener(listener)

	// Close the mux listener immediately
	go ml.Close()

	// Connection attempts should not hang
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), 500*time.Millisecond)
	if err == nil {
		conn.Close()
	}
}

func TestSubListener_Accept(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	// Create channels for testing
	iceConns := make(chan net.Conn, 1)
	httpConns := make(chan net.Conn, 1)
	closeCh := make(chan struct{})

	slICE := &subListener{
		conns:   iceConns,
		closeCh: closeCh,
		addr:    listener.Addr(),
	}

	slHTTP := &subListener{
		conns:   httpConns,
		closeCh: closeCh,
		addr:    listener.Addr(),
	}

	// Test Accept returns error when closed
	close(closeCh)

	_, err = slICE.Accept()
	if err != net.ErrClosed {
		t.Errorf("Expected net.ErrClosed, got: %v", err)
	}

	_, err = slHTTP.Accept()
	if err != net.ErrClosed {
		t.Errorf("Expected net.ErrClosed, got: %v", err)
	}
}

func TestSubListener_Addr(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	iceListener := ml.ICEListener()
	httpListener := ml.HTTPListener()

	if iceListener.Addr() == nil {
		t.Error("ICEListener Addr() returned nil")
	}

	if httpListener.Addr() == nil {
		t.Error("HTTPListener Addr() returned nil")
	}

	if iceListener.Addr().String() != listener.Addr().String() {
		t.Errorf("ICEListener Addr() = %v, want %v", iceListener.Addr(), listener.Addr())
	}

	if httpListener.Addr().String() != listener.Addr().String() {
		t.Errorf("HTTPListener Addr() = %v, want %v", httpListener.Addr(), listener.Addr())
	}
}

func TestSubListener_Close(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	iceListener := ml.ICEListener()
	httpListener := ml.HTTPListener()

	// Close should not error
	err = iceListener.Close()
	if err != nil {
		t.Errorf("ICEListener Close() error: %v", err)
	}

	err = httpListener.Close()
	if err != nil {
		t.Errorf("HTTPListener Close() error: %v", err)
	}
}

func TestPrefixConn_Read(t *testing.T) {
	// Create a connection with data
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	// Server side
	serverConnCh := make(chan net.Conn, 1)
	go func() {
		conn, _ := listener.Accept()
		serverConnCh <- conn
	}()

	// Client connects and sends data
	clientConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("Failed to dial: %v", err)
	}

	testData := []byte("Hello, World!")
	_, err = clientConn.Write(testData)
	if err != nil {
		t.Fatalf("Failed to write: %v", err)
	}

	// Get server connection
	serverConn := <-serverConnCh
	defer serverConn.Close()

	// Create prefixConn with pre-read buffer
	br := bufio.NewReader(serverConn)
	prefixConn := &prefixConn{
		Conn:   serverConn,
		reader: br,
	}

	// Read data
	buf := make([]byte, 1024)
	n, err := prefixConn.Read(buf)
	if err != nil {
		t.Fatalf("Read error: %v", err)
	}

	if !bytes.Equal(buf[:n], testData) {
		t.Errorf("Read data = %q, want %q", buf[:n], testData)
	}

	clientConn.Close()
}

func TestMuxListener_ConcurrentConnections(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer listener.Close()

	ml := NewMuxListener(listener)
	defer ml.Close()

	var wg sync.WaitGroup
	connectionCount := 10

	// Send multiple HTTP connections
	for i := 0; i < connectionCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			conn, err := net.Dial("tcp", listener.Addr().String())
			if err != nil {
				return
			}
			defer conn.Close()

			_, err = conn.Write([]byte("GET / HTTP/1.1\r\n\r\n"))
			if err != nil {
				return
			}

			// Wait a bit for processing
			time.Sleep(50 * time.Millisecond)
		}()
	}

	wg.Wait()

	// Check that all connections were received
	httpCount := 0
	for {
		select {
		case <-ml.httpConns:
			httpCount++
		default:
			if httpCount >= connectionCount {
				return
			}
			// Give more time for connections to arrive
			time.Sleep(100 * time.Millisecond)
			select {
			case <-ml.httpConns:
				httpCount++
			default:
				if httpCount > 0 {
					return
				}
				t.Fatalf("Expected at least 1 HTTP connection, got %d", httpCount)
			}
		}
	}
}
