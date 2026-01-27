package transport

import (
	"bufio"
	"net"
	"sync"
)

// MuxListener is a protocol multiplexer that distinguishes ICE TCP from HTTP traffic based on the first byte
type MuxListener struct {
	listener    net.Listener
	iceConns    chan net.Conn
	httpConns   chan net.Conn
	closed      bool
	closeMu     sync.Mutex
	closeOnce   sync.Once
	closeCh     chan struct{}
}

// NewMuxListener creates a new protocol multiplexer
func NewMuxListener(listener net.Listener) *MuxListener {
	ml := &MuxListener{
		listener:  listener,
		iceConns:  make(chan net.Conn, 16),
		httpConns: make(chan net.Conn, 16),
		closeCh:   make(chan struct{}),
	}
	go ml.accept()
	return ml
}

// accept accepts connections and dispatches them
func (ml *MuxListener) accept() {
	for {
		conn, err := ml.listener.Accept()
		if err != nil {
			ml.closeMu.Lock()
			closed := ml.closed
			ml.closeMu.Unlock()
			if closed {
				return
			}
			continue
		}

		go ml.dispatch(conn)
	}
}

// dispatch dispatches connections based on the first byte
func (ml *MuxListener) dispatch(conn net.Conn) {
	// Use bufio.Reader to peek at the first byte
	br := bufio.NewReader(conn)
	firstByte, err := br.Peek(1)
	if err != nil {
		conn.Close()
		return
	}

	// Create a connection with pre-read buffer
	prefixConn := &prefixConn{
		Conn:   conn,
		reader: br,
	}

	// Determine protocol type
	// HTTP requests start with ASCII letters (G=0x47, P=0x50, H=0x48, D=0x44, O=0x4F, C=0x43, T=0x54)
	// STUN/ICE messages start with specific format, usually first byte is 0x00 or 0x01
	if isHTTPRequest(firstByte[0]) {
		select {
		case ml.httpConns <- prefixConn:
		case <-ml.closeCh:
			conn.Close()
		}
	} else {
		select {
		case ml.iceConns <- prefixConn:
		case <-ml.closeCh:
			conn.Close()
		}
	}
}

// isHTTPRequest checks if the first byte indicates an HTTP request
func isHTTPRequest(b byte) bool {
	// HTTP method first letters: G(ET), P(OST/UT/ATCH), H(EAD), D(ELETE), O(PTIONS), C(ONNECT), T(RACE)
	return b == 'G' || b == 'P' || b == 'H' || b == 'D' || b == 'O' || b == 'C' || b == 'T'
}

// ICEListener returns a listener for ICE connections
func (ml *MuxListener) ICEListener() net.Listener {
	return &subListener{
		conns:   ml.iceConns,
		closeCh: ml.closeCh,
		addr:    ml.listener.Addr(),
	}
}

// HTTPListener returns a listener for HTTP connections
func (ml *MuxListener) HTTPListener() net.Listener {
	return &subListener{
		conns:   ml.httpConns,
		closeCh: ml.closeCh,
		addr:    ml.listener.Addr(),
	}
}

// Close closes the listener
func (ml *MuxListener) Close() error {
	ml.closeOnce.Do(func() {
		ml.closeMu.Lock()
		ml.closed = true
		ml.closeMu.Unlock()
		close(ml.closeCh)
		ml.listener.Close()
	})
	return nil
}

// subListener is a sub-listener that channels connections
type subListener struct {
	conns   chan net.Conn
	closeCh chan struct{}
	addr    net.Addr
}

func (sl *subListener) Accept() (net.Conn, error) {
	select {
	case conn := <-sl.conns:
		return conn, nil
	case <-sl.closeCh:
		return nil, net.ErrClosed
	}
}

func (sl *subListener) Close() error {
	return nil // Closed by MuxListener
}

func (sl *subListener) Addr() net.Addr {
	return sl.addr
}

// prefixConn is a connection with pre-read buffer
type prefixConn struct {
	net.Conn
	reader *bufio.Reader
}

func (pc *prefixConn) Read(b []byte) (int, error) {
	return pc.reader.Read(b)
}
