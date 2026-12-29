// Package applink connects the GoVault app with its browser helper over
// a Unix socket in the app's data directory, so the helper shares the
// app's unlock: when the app unlocks, the helper receives the vault key;
// when it locks, the helper locks too. The helper can also ask the app to
// sync, and hears when the app has written a new vault copy. In the other
// direction the helper tells the app when the user locked or unlocked in
// the browser, so that both follow each other.
//
// The app hands the key only to a peer its Verify accepts; on macOS that
// is a program with the helper's identifier, signed with the app's own
// certificate (package codesign).
//
// Messages are JSON, one per line. The app sends State on connect and on
// every change, and Synced after it wrote a new snapshot; the helper may
// send Sync, Lock and Unlock.
package applink

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// SocketName is the socket's file name in the app's data directory.
const SocketName = "browser.sock"

// Message is one line on the socket.
type Message struct {
	Type    string `json:"type"` // "state", "synced", "sync", "lock" or "unlock"
	Account string `json:"account,omitempty"`
	// Key is the vault's user key: in a "state" of an unlocked app, and in
	// an "unlock" from the helper.
	Key []byte `json:"key,omitempty"`
}

// State is what the app reports of its lock.
type State struct {
	Unlocked bool
	Account  string
	Key      []byte
}

// ---- App side ----

// Server is the app's end.
type Server struct {
	// Path is the socket's path.
	Path string
	// Verify accepts or rejects a connecting peer before it hears
	// anything.
	Verify func(*net.UnixConn) error
	// Current returns the app's lock state, with a copy of the key when
	// unlocked.
	Current func() State
	// Sync asks the app to sync; it may be nil.
	Sync func()
	// Lock and Unlock pass on a lock or unlock in the browser; they may
	// be nil. Unlock must copy key, which is cleared after it returns, and
	// must check that the key opens the vault.
	Lock   func()
	Unlock func(account string, key []byte)

	mu    sync.Mutex
	ln    *net.UnixListener
	conns map[*net.UnixConn]*sync.Mutex
}

// Listen starts serving. A stale socket from an earlier run is replaced.
func (s *Server) Listen() error {
	if s.Verify == nil || s.Current == nil {
		return errors.New("applink: Verify and Current are required")
	}
	_ = os.Remove(s.Path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: s.Path, Net: "unix"})
	if err != nil {
		return err
	}
	ln.SetUnlinkOnClose(true)
	if err := os.Chmod(s.Path, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	s.mu.Lock()
	s.ln, s.conns = ln, map[*net.UnixConn]*sync.Mutex{}
	s.mu.Unlock()
	go s.accept(ln)
	return nil
}

func (s *Server) accept(ln *net.UnixListener) {
	for {
		conn, err := ln.AcceptUnix()
		if err != nil {
			return
		}
		go s.serve(conn)
	}
}

func (s *Server) serve(conn *net.UnixConn) {
	defer conn.Close()
	if err := s.Verify(conn); err != nil {
		return
	}
	wmu := &sync.Mutex{}
	s.mu.Lock()
	if s.conns == nil {
		s.mu.Unlock()
		return
	}
	s.conns[conn] = wmu
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
	}()
	if err := send(conn, wmu, stateMessage(s.Current())); err != nil {
		return
	}
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		var m Message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			return
		}
		switch {
		case m.Type == "sync" && s.Sync != nil:
			s.Sync()
		case m.Type == "lock" && s.Lock != nil:
			s.Lock()
		case m.Type == "unlock" && s.Unlock != nil && len(m.Key) > 0:
			s.Unlock(m.Account, m.Key)
		}
		clear(m.Key)
	}
}

func stateMessage(st State) Message {
	m := Message{Type: "state", Account: st.Account}
	if st.Unlocked {
		m.Key = st.Key
	}
	return m
}

func send(conn net.Conn, wmu *sync.Mutex, m Message) error {
	b, err := json.Marshal(m)
	clear(m.Key)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	wmu.Lock()
	defer wmu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = conn.Write(b)
	clear(b)
	return err
}

func (s *Server) broadcast(msg func() Message) {
	s.mu.Lock()
	conns := make(map[*net.UnixConn]*sync.Mutex, len(s.conns))
	for c, w := range s.conns {
		conns[c] = w
	}
	s.mu.Unlock()
	for c, w := range conns {
		if send(c, w, msg()) != nil {
			_ = c.Close()
		}
	}
}

// NotifyState tells every helper the app's current lock state.
func (s *Server) NotifyState() {
	s.broadcast(func() Message { return stateMessage(s.Current()) })
}

// NotifySynced tells every helper the app wrote a new vault copy.
func (s *Server) NotifySynced() {
	s.broadcast(func() Message { return Message{Type: "synced"} })
}

// Close stops serving and drops the helpers.
func (s *Server) Close() {
	s.mu.Lock()
	ln, conns := s.ln, s.conns
	s.ln, s.conns = nil, nil
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
	for c := range conns {
		_ = c.Close()
	}
}

// ---- Helper side ----

// Client is the helper's end. It reconnects while Run runs.
type Client struct {
	Path string
	// OnState and OnSynced run on Run's goroutine.
	OnState  func(State)
	OnSynced func()
	// OnDisconnect runs when an established connection ends.
	OnDisconnect func()
	// Retry is the wait between connection attempts; 0 means 3 s.
	Retry time.Duration

	mu   sync.Mutex
	conn net.Conn
	// wmu keeps messages from interleaving on the connection.
	wmu sync.Mutex
}

// Connected reports whether the app is reachable now.
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil
}

// RequestSync asks the app to sync; false if it is not connected.
func (c *Client) RequestSync() bool {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return false
	}
	return send(conn, &c.wmu, Message{Type: "sync"}) == nil
}

// RequestLock asks the app to lock; false if it is not connected.
func (c *Client) RequestLock() bool {
	return c.sendIfConnected(Message{Type: "lock"})
}

// RequestUnlock gives the app the user key of account, which the user
// just unlocked in the browser; false if the app is not connected.
func (c *Client) RequestUnlock(account string, key []byte) bool {
	return c.sendIfConnected(Message{Type: "unlock", Account: account, Key: append([]byte(nil), key...)})
}

func (c *Client) sendIfConnected(m Message) bool {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		clear(m.Key)
		return false
	}
	return send(conn, &c.wmu, m) == nil
}

// Run connects to the app and handles its messages until ctx ends.
func (c *Client) Run(ctx context.Context) {
	retry := c.Retry
	if retry == 0 {
		retry = 3 * time.Second
	}
	for ctx.Err() == nil {
		if owned(c.Path) {
			if conn, err := net.DialTimeout("unix", c.Path, time.Second); err == nil {
				c.handle(ctx, conn)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(retry):
		}
	}
}

// owned reports a socket that belongs to this user, as a socket placed
// by someone else in a shared directory would not.
func owned(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return false
	}
	return ownedByMe(info)
}

func (c *Client) handle(ctx context.Context, conn net.Conn) {
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer func() {
		stop()
		_ = conn.Close()
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		if c.OnDisconnect != nil {
			c.OnDisconnect()
		}
	}()
	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		var m Message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			return
		}
		switch m.Type {
		case "state":
			if c.OnState != nil {
				c.OnState(State{Unlocked: len(m.Key) > 0, Account: m.Account, Key: m.Key})
			}
			clear(m.Key)
		case "synced":
			if c.OnSynced != nil {
				c.OnSynced()
			}
		}
	}
}

// DefaultPath is the socket in dataDir.
func DefaultPath(dataDir string) string { return filepath.Join(dataDir, SocketName) }
