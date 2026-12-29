package applink

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeApp struct {
	mu    sync.Mutex
	state State
	syncs int
}

func (a *fakeApp) current() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.state
	st.Key = bytes.Clone(st.Key)
	return st
}

func shortDir(t *testing.T) string {
	// Unix socket paths are limited to about 100 bytes; t.TempDir can be
	// longer on macOS.
	dir, err := os.MkdirTemp("/tmp", "applink")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStateSyncAndLock(t *testing.T) {
	dir := shortDir(t)
	app := &fakeApp{state: State{Unlocked: true, Account: "acct", Key: []byte("0123456789")}}
	srv := &Server{
		Path:    DefaultPath(dir),
		Verify:  func(*net.UnixConn) error { return nil },
		Current: app.current,
		Sync:    func() { app.mu.Lock(); app.syncs++; app.mu.Unlock() },
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if info, err := os.Stat(srv.Path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %v, %v", info.Mode(), err)
	}

	var mu sync.Mutex
	var states []State
	synced := 0
	cl := &Client{
		Path:     srv.Path,
		Retry:    20 * time.Millisecond,
		OnState:  func(s State) { mu.Lock(); s.Key = bytes.Clone(s.Key); states = append(states, s); mu.Unlock() },
		OnSynced: func() { mu.Lock(); synced++; mu.Unlock() },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cl.Run(ctx)

	last := func() State { mu.Lock(); defer mu.Unlock(); return states[len(states)-1] }
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(states) }
	waitFor(t, "first state", func() bool { return count() == 1 })
	if s := last(); !s.Unlocked || s.Account != "acct" || string(s.Key) != "0123456789" {
		t.Fatalf("first state = %+v", s)
	}
	if !cl.RequestSync() {
		t.Fatal("sync request not sent")
	}
	waitFor(t, "sync", func() bool { app.mu.Lock(); defer app.mu.Unlock(); return app.syncs == 1 })
	srv.NotifySynced()
	waitFor(t, "synced", func() bool { mu.Lock(); defer mu.Unlock(); return synced == 1 })

	app.mu.Lock()
	app.state = State{Account: "acct"}
	app.mu.Unlock()
	srv.NotifyState()
	waitFor(t, "lock", func() bool { return count() == 2 })
	if s := last(); s.Unlocked || len(s.Key) != 0 {
		t.Fatalf("locked state = %+v", s)
	}

	// The app quits: the helper notices and reconnects when it is back.
	srv.Close()
	waitFor(t, "disconnect", func() bool { return !cl.Connected() })
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reconnect", func() bool { return count() == 3 })
}

func TestRejectedPeerHearsNothing(t *testing.T) {
	dir := shortDir(t)
	srv := &Server{
		Path:    filepath.Join(dir, SocketName),
		Verify:  func(*net.UnixConn) error { return errors.New("not our helper") },
		Current: func() State { return State{Unlocked: true, Account: "a", Key: []byte("secret")} },
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	conn, err := net.Dial("unix", srv.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 64)
	if n, _ := conn.Read(buf); n != 0 {
		t.Fatalf("rejected peer read %q", buf[:n])
	}
}

func TestClientIgnoresForeignFiles(t *testing.T) {
	dir := shortDir(t)
	path := filepath.Join(dir, SocketName)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if owned(path) {
		t.Fatal("a plain file counts as the app's socket")
	}
}

func TestHelperLocksAndUnlocksTheApp(t *testing.T) {
	dir := shortDir(t)
	var mu sync.Mutex
	var got []string
	srv := &Server{
		Path:    DefaultPath(dir),
		Verify:  func(*net.UnixConn) error { return nil },
		Current: func() State { return State{Account: "acct"} },
		Lock:    func() { mu.Lock(); got = append(got, "lock"); mu.Unlock() },
		Unlock: func(account string, key []byte) {
			mu.Lock()
			got = append(got, "unlock "+account+" "+string(key))
			mu.Unlock()
		},
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	cl := &Client{Path: srv.Path, Retry: 20 * time.Millisecond}
	if cl.RequestLock() || cl.RequestUnlock("acct", []byte("k")) {
		t.Fatal("sent without a connection")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cl.Run(ctx)
	waitFor(t, "connect", cl.Connected)

	key := []byte("0123456789")
	if !cl.RequestUnlock("acct", key) || !cl.RequestLock() {
		t.Fatal("not sent")
	}
	if string(key) != "0123456789" {
		t.Fatal("the caller's key was cleared")
	}
	waitFor(t, "both", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 2 })
	if got[0] != "unlock acct 0123456789" || got[1] != "lock" {
		t.Fatalf("app heard %q", got)
	}
}
