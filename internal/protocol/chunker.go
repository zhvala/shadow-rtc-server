package protocol

import (
	"sync"
	"time"
)

// MaxChunkSize is the recommended maximum message size for WebRTC DataChannel
const MaxChunkSize = 16 * 1024 // 16 KB

// Chunker is a message chunker
type Chunker struct {
	maxSize int
}

// NewChunker creates a new chunker
func NewChunker() *Chunker {
	return &Chunker{maxSize: MaxChunkSize}
}

// Chunk splits large data into smaller pieces
func (c *Chunker) Chunk(data []byte, requestID string, msgType MessageType) []Message {
	if len(data) <= c.maxSize {
		return []Message{{
			Type:      msgType,
			RequestID: requestID,
			Sequence:  0,
			Total:     1,
			Final:     true,
			Payload:   data,
		}}
	}

	total := (len(data) + c.maxSize - 1) / c.maxSize
	messages := make([]Message, 0, total)

	for i := 0; i < total; i++ {
		start := i * c.maxSize
		end := start + c.maxSize
		if end > len(data) {
			end = len(data)
		}

		messages = append(messages, Message{
			Type:      msgType,
			RequestID: requestID,
			Sequence:  uint32(i),
			Total:     uint32(total),
			Final:     i == total-1,
			Payload:   data[start:end],
		})
	}

	return messages
}

// reassemblyBuffer holds chunks for reassembly
type reassemblyBuffer struct {
	chunks   map[uint32][]byte
	total    uint32
	received uint32
	created  time.Time
}

// Reassembler is a message reassembler
type Reassembler struct {
	mu      sync.Mutex
	pending map[string]*reassemblyBuffer
	timeout time.Duration
}

// NewReassembler creates a new reassembler
func NewReassembler(timeout time.Duration) *Reassembler {
	r := &Reassembler{
		pending: make(map[string]*reassemblyBuffer),
		timeout: timeout,
	}
	go r.cleanupLoop()
	return r
}

// Add adds a message chunk, returns complete data and whether it's finished
func (r *Reassembler) Add(msg Message) ([]byte, bool) {
	// If single-chunk message, return directly
	if msg.Total == 1 {
		return msg.Payload, true
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	buf, exists := r.pending[msg.RequestID]
	if !exists {
		buf = &reassemblyBuffer{
			chunks:  make(map[uint32][]byte),
			total:   msg.Total,
			created: time.Now(),
		}
		r.pending[msg.RequestID] = buf
	}

	// Avoid adding duplicate chunks with the same sequence number
	if _, ok := buf.chunks[msg.Sequence]; ok {
		return nil, false
	}

	buf.chunks[msg.Sequence] = msg.Payload
	buf.received++

	if buf.received == buf.total {
		// Reassembly complete - pre-calculate total size and pre-allocate
		totalSize := 0
		for _, chunk := range buf.chunks {
			totalSize += len(chunk)
		}
		data := make([]byte, 0, totalSize)
		for i := uint32(0); i < buf.total; i++ {
			data = append(data, buf.chunks[i]...)
		}
		delete(r.pending, msg.RequestID)
		return data, true
	}

	return nil, false
}

// cleanupLoop periodically cleans up expired reassembly buffers
func (r *Reassembler) cleanupLoop() {
	ticker := time.NewTicker(r.timeout / 2)
	defer ticker.Stop()

	for range ticker.C {
		r.mu.Lock()
		now := time.Now()
		for id, buf := range r.pending {
			if now.Sub(buf.created) > r.timeout {
				delete(r.pending, id)
			}
		}
		r.mu.Unlock()
	}
}


# Additional configuration added


# Modified at 2026-01-28T07:45:26.592717


# Additional configuration added

# Additional configuration added
