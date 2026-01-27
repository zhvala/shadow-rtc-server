package protocol

import (
	"bytes"
	"testing"
	"time"
)

func TestChunker_SingleChunk(t *testing.T) {
	chunker := NewChunker()
	data := []byte("small data")
	requestID := "req-123"

	chunks := chunker.Chunk(data, requestID, TypeRequest)

	if len(chunks) != 1 {
		t.Fatalf("Expected 1 chunk, got %d", len(chunks))
	}

	chunk := chunks[0]
	if chunk.Type != TypeRequest {
		t.Errorf("Type = %v, want %v", chunk.Type, TypeRequest)
	}
	if chunk.RequestID != requestID {
		t.Errorf("RequestID = %q, want %q", chunk.RequestID, requestID)
	}
	if chunk.Sequence != 0 {
		t.Errorf("Sequence = %d, want 0", chunk.Sequence)
	}
	if chunk.Total != 1 {
		t.Errorf("Total = %d, want 1", chunk.Total)
	}
	if !chunk.Final {
		t.Error("Final should be true")
	}
	if !bytes.Equal(chunk.Payload, data) {
		t.Errorf("Payload = %q, want %q", chunk.Payload, data)
	}
}

func TestChunker_MultipleChunks(t *testing.T) {
	chunker := NewChunker()

	// Create data larger than MaxChunkSize (16KB)
	dataSize := MaxChunkSize*3 + 100
	data := make([]byte, dataSize)
	for i := range data {
		data[i] = byte(i % 256)
	}
	requestID := "req-large"

	chunks := chunker.Chunk(data, requestID, TypeResponse)

	expectedChunks := (dataSize + MaxChunkSize - 1) / MaxChunkSize
	if len(chunks) != expectedChunks {
		t.Fatalf("Expected %d chunks, got %d", expectedChunks, len(chunks))
	}

	// Verify sequence numbers and final flag
	for i, chunk := range chunks {
		if chunk.Sequence != uint32(i) {
			t.Errorf("Chunk %d: Sequence = %d, want %d", i, chunk.Sequence, i)
		}
		if chunk.Total != uint32(expectedChunks) {
			t.Errorf("Chunk %d: Total = %d, want %d", i, chunk.Total, expectedChunks)
		}
		if chunk.RequestID != requestID {
			t.Errorf("Chunk %d: RequestID = %q, want %q", i, chunk.RequestID, requestID)
		}
		if chunk.Type != TypeResponse {
			t.Errorf("Chunk %d: Type = %v, want %v", i, chunk.Type, TypeResponse)
		}

		expectedFinal := i == len(chunks)-1
		if chunk.Final != expectedFinal {
			t.Errorf("Chunk %d: Final = %v, want %v", i, chunk.Final, expectedFinal)
		}
	}

	// Verify data integrity by concatenating all chunks
	var reassembled []byte
	for _, chunk := range chunks {
		reassembled = append(reassembled, chunk.Payload...)
	}
	if !bytes.Equal(reassembled, data) {
		t.Error("Reassembled data does not match original")
	}
}

func TestChunker_ExactMultiple(t *testing.T) {
	chunker := NewChunker()

	// Data exactly 2 * MaxChunkSize
	data := make([]byte, MaxChunkSize*2)
	chunks := chunker.Chunk(data, "req", TypeRequest)

	if len(chunks) != 2 {
		t.Fatalf("Expected 2 chunks, got %d", len(chunks))
	}
}

func TestChunker_BoundarySize(t *testing.T) {
	chunker := NewChunker()

	// Data exactly MaxChunkSize (should be single chunk)
	data := make([]byte, MaxChunkSize)
	chunks := chunker.Chunk(data, "req", TypeRequest)

	if len(chunks) != 1 {
		t.Fatalf("Expected 1 chunk for MaxChunkSize data, got %d", len(chunks))
	}

	// Data MaxChunkSize + 1 (should be 2 chunks)
	data = make([]byte, MaxChunkSize+1)
	chunks = chunker.Chunk(data, "req", TypeRequest)

	if len(chunks) != 2 {
		t.Fatalf("Expected 2 chunks for MaxChunkSize+1 data, got %d", len(chunks))
	}
}

func TestReassembler_SingleMessage(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)

	msg := Message{
		Type:      TypeResponse,
		RequestID: "req-1",
		Sequence:  0,
		Total:     1,
		Final:     true,
		Payload:   []byte("single message"),
	}

	data, complete := reassembler.Add(msg)

	if !complete {
		t.Error("Expected complete=true for single message")
	}
	if !bytes.Equal(data, msg.Payload) {
		t.Errorf("Data = %q, want %q", data, msg.Payload)
	}
}

func TestReassembler_MultipleChunks_InOrder(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)
	requestID := "req-multi"

	messages := []Message{
		{RequestID: requestID, Sequence: 0, Total: 3, Final: false, Payload: []byte("chunk0-")},
		{RequestID: requestID, Sequence: 1, Total: 3, Final: false, Payload: []byte("chunk1-")},
		{RequestID: requestID, Sequence: 2, Total: 3, Final: true, Payload: []byte("chunk2")},
	}

	var finalData []byte
	var finalComplete bool

	for i, msg := range messages {
		data, complete := reassembler.Add(msg)
		if i < len(messages)-1 {
			if complete {
				t.Errorf("Message %d: unexpected complete=true", i)
			}
			if data != nil {
				t.Errorf("Message %d: unexpected data returned", i)
			}
		} else {
			finalData = data
			finalComplete = complete
		}
	}

	if !finalComplete {
		t.Error("Final message: expected complete=true")
	}

	expected := []byte("chunk0-chunk1-chunk2")
	if !bytes.Equal(finalData, expected) {
		t.Errorf("Reassembled data = %q, want %q", finalData, expected)
	}
}

func TestReassembler_OutOfOrder(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)
	requestID := "req-ooo"

	// Send chunks out of order: 2, 0, 1
	messages := []Message{
		{RequestID: requestID, Sequence: 2, Total: 3, Final: true, Payload: []byte("C")},
		{RequestID: requestID, Sequence: 0, Total: 3, Final: false, Payload: []byte("A")},
		{RequestID: requestID, Sequence: 1, Total: 3, Final: false, Payload: []byte("B")},
	}

	var finalData []byte
	var finalComplete bool

	for _, msg := range messages {
		data, complete := reassembler.Add(msg)
		if complete {
			finalData = data
			finalComplete = true
		}
	}

	if !finalComplete {
		t.Error("Expected complete after all chunks received")
	}

	expected := []byte("ABC")
	if !bytes.Equal(finalData, expected) {
		t.Errorf("Reassembled data = %q, want %q", finalData, expected)
	}
}

func TestReassembler_Duplicate(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)
	requestID := "req-dup"

	msg := Message{RequestID: requestID, Sequence: 0, Total: 2, Final: false, Payload: []byte("A")}

	// First add
	_, complete1 := reassembler.Add(msg)
	if complete1 {
		t.Error("First add: unexpected complete")
	}

	// Duplicate add (same sequence)
	_, complete2 := reassembler.Add(msg)
	if complete2 {
		t.Error("Duplicate add: should not complete")
	}

	// Add final chunk
	finalMsg := Message{RequestID: requestID, Sequence: 1, Total: 2, Final: true, Payload: []byte("B")}
	data, complete := reassembler.Add(finalMsg)

	if !complete {
		t.Error("Final add: expected complete")
	}
	if !bytes.Equal(data, []byte("AB")) {
		t.Errorf("Data = %q, want %q", data, "AB")
	}
}

func TestReassembler_MultipleRequests(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)

	// Interleaved messages from two requests
	messages := []Message{
		{RequestID: "req-1", Sequence: 0, Total: 2, Payload: []byte("1A")},
		{RequestID: "req-2", Sequence: 0, Total: 2, Payload: []byte("2A")},
		{RequestID: "req-1", Sequence: 1, Total: 2, Final: true, Payload: []byte("1B")},
		{RequestID: "req-2", Sequence: 1, Total: 2, Final: true, Payload: []byte("2B")},
	}

	results := make(map[string][]byte)

	for _, msg := range messages {
		data, complete := reassembler.Add(msg)
		if complete {
			results[msg.RequestID] = data
		}
	}

	if len(results) != 2 {
		t.Fatalf("Expected 2 complete requests, got %d", len(results))
	}

	if !bytes.Equal(results["req-1"], []byte("1A1B")) {
		t.Errorf("req-1 data = %q, want %q", results["req-1"], "1A1B")
	}
	if !bytes.Equal(results["req-2"], []byte("2A2B")) {
		t.Errorf("req-2 data = %q, want %q", results["req-2"], "2A2B")
	}
}

func TestChunkerReassembler_RoundTrip(t *testing.T) {
	chunker := NewChunker()
	reassembler := NewReassembler(5 * time.Second)

	// Test with various data sizes
	sizes := []int{100, MaxChunkSize - 1, MaxChunkSize, MaxChunkSize + 1, MaxChunkSize*3 + 500}

	for _, size := range sizes {
		t.Run("size_"+string(rune(size)), func(t *testing.T) {
			original := make([]byte, size)
			for i := range original {
				original[i] = byte(i % 256)
			}
			requestID := "roundtrip"

			// Chunk
			chunks := chunker.Chunk(original, requestID, TypeRequest)

			// Reassemble
			var reassembled []byte
			var complete bool
			for _, chunk := range chunks {
				reassembled, complete = reassembler.Add(chunk)
			}

			if !complete {
				t.Error("Expected complete after all chunks")
			}
			if !bytes.Equal(reassembled, original) {
				t.Errorf("Round-trip failed: lengths %d vs %d", len(reassembled), len(original))
			}
		})
	}
}

func TestReassembler_EmptyPayload(t *testing.T) {
	reassembler := NewReassembler(5 * time.Second)

	msg := Message{
		RequestID: "req-empty",
		Sequence:  0,
		Total:     1,
		Final:     true,
		Payload:   []byte{},
	}

	data, complete := reassembler.Add(msg)

	if !complete {
		t.Error("Expected complete")
	}
	if len(data) != 0 {
		t.Errorf("Expected empty data, got %d bytes", len(data))
	}
}
