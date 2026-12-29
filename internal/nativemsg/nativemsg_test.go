package nativemsg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	in := map[string]any{"id": 7.0, "type": "ping", "text": "ünïcode"}
	if err := Write(&buf, in); err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint32(buf.Bytes()); int(got) != buf.Len()-4 {
		t.Fatalf("length prefix %d, body %d bytes", got, buf.Len()-4)
	}
	var out map[string]any
	if err := Read(&buf, &out); err != nil {
		t.Fatal(err)
	}
	if out["id"] != 7.0 || out["type"] != "ping" || out["text"] != "ünïcode" {
		t.Fatalf("read %v", out)
	}
	if err := Read(&buf, &out); err != io.EOF {
		t.Fatalf("read after the last message = %v, want io.EOF", err)
	}
}

func frame(size uint32, body string) *bytes.Reader {
	b := binary.LittleEndian.AppendUint32(nil, size)
	return bytes.NewReader(append(b, body...))
}

func TestReadRejectsBadFrames(t *testing.T) {
	var v any
	if err := Read(frame(MaxRequest+1, ""), &v); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized = %v", err)
	}
	if err := Read(frame(0, ""), &v); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty = %v", err)
	}
	if err := Read(frame(10, `{"a":`), &v); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated body = %v", err)
	}
	if err := Read(bytes.NewReader([]byte{1, 0}), &v); err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated length = %v", err)
	}
	if err := Read(frame(3, "{x}"), &v); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestWriteRejectsOversizedResponse(t *testing.T) {
	if err := Write(io.Discard, strings.Repeat("x", MaxResponse)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized response = %v", err)
	}
}
