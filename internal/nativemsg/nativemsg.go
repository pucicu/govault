// Package nativemsg reads and writes browser native messaging frames: a
// 32-bit message length in native byte order, then that many bytes of
// UTF-8 JSON. Every platform GoVault supports is little-endian.
package nativemsg

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// MaxRequest is the largest message the host accepts. Requests are small;
// a limit keeps a broken or hostile sender from making the host allocate
// without bound.
const MaxRequest = 64 << 10

// MaxResponse is the largest message Firefox and Chrome take from a host.
const MaxResponse = 1 << 20

var (
	ErrTooLarge = errors.New("nativemsg: message too large")
	ErrEmpty    = errors.New("nativemsg: empty message")
)

// Read reads one message into v. It returns io.EOF when the browser closed
// the pipe between messages.
func Read(r io.Reader, v any) error {
	var size uint32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return fmt.Errorf("nativemsg: truncated length: %w", err)
		}
		return err
	}
	if size == 0 {
		return ErrEmpty
	}
	if size > MaxRequest {
		return ErrTooLarge
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return fmt.Errorf("nativemsg: truncated message: %w", err)
	}
	return json.Unmarshal(buf, v)
}

// Write writes v as one message.
func Write(w io.Writer, v any) error {
	buf, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(buf) > MaxResponse {
		return ErrTooLarge
	}
	frame := make([]byte, 4+len(buf))
	binary.LittleEndian.PutUint32(frame, uint32(len(buf)))
	copy(frame[4:], buf)
	_, err = w.Write(frame)
	return err
}
