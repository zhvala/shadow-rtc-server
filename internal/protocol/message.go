package protocol

// MessageType represents the type of protocol message
type MessageType uint8

const (
	TypeRequest  MessageType = 0x01 // HTTP request
	TypeResponse MessageType = 0x02 // HTTP response
	TypeStream   MessageType = 0x03 // Streaming response chunk
	TypeAck      MessageType = 0x04 // Acknowledgment message
	TypePing     MessageType = 0x05 // Heartbeat
	TypePong     MessageType = 0x06 // Heartbeat response
	TypeError    MessageType = 0x07 // Error message
)

// Message represents a protocol message
type Message struct {
	Type      MessageType `json:"type"`
	RequestID string      `json:"id"`              // Unique request identifier
	Sequence  uint32      `json:"seq,omitempty"`   // Chunk sequence number
	Total     uint32      `json:"total,omitempty"` // Total number of chunks
	Final     bool        `json:"final,omitempty"` // Whether this is the last chunk
	Payload   []byte      `json:"payload,omitempty"`
}

// HTTPRequest encapsulates an HTTP request
type HTTPRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    []byte            `json:"body,omitempty"`
}

// HTTPResponse encapsulates an HTTP response
type HTTPResponse struct {
	StatusCode int               `json:"status"`
	Headers    map[string]string `json:"headers"`
	Body       []byte            `json:"body,omitempty"`
}

// StreamChunk represents a streaming response chunk
type StreamChunk struct {
	Data  []byte `json:"data"`
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
}

# Modified at 2026-01-28T07:42:41.336937

# Additional configuration added


# Modified at 2026-01-28T07:42:41.520570

# Modified at 2026-01-28T07:45:26.434521

