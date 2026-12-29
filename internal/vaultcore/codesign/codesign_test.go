package codesign

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSameSignerRequirement(t *testing.T) {
	got, err := SameSignerRequirement("dev.govault.browser", make([]byte, 20))
	if err != nil || got != `identifier "dev.govault.browser" and certificate leaf = H"0000000000000000000000000000000000000000"` {
		t.Fatalf("requirement = %q, %v", got, err)
	}
	if _, err := SameSignerRequirement(`x" or true`, make([]byte, 20)); err == nil {
		t.Fatal("quote in identifier accepted")
	}
}

// A plain test binary has no certificate signature, so the process (its
// own peer here) meets no requirement. Signed with a certificate
// (go test -c, codesign -s …, run), it also checks the positive case.
func TestSelfAndPeerOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	leaf, leafErr := SelfLeaf()
	if leafErr != nil && !errors.Is(leafErr, ErrUnsigned) {
		t.Fatalf("SelfLeaf = %v", leafErr)
	}
	path := filepath.Join(t.TempDir(), "s")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("unix", path)
		if err == nil {
			defer c.Close()
			buf := make([]byte, 1)
			_, _ = c.Read(buf)
		}
	}()
	conn, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	token, err := PeerAuditToken(conn)
	if err != nil || len(token) != 32 {
		t.Fatalf("token = %x, %v", token, err)
	}
	req, _ := SameSignerRequirement("dev.govault.browser", make([]byte, 20))
	if err := CheckAuditToken(token, req); !errors.Is(err, ErrRejected) {
		t.Fatalf("check of an ad-hoc peer = %v", err)
	}
	if leafErr != nil {
		t.Log("unsigned test binary: positive check skipped")
		return
	}
	if err := CheckAuditToken(token, fmt.Sprintf(`certificate leaf = H"%x"`, leaf)); err != nil {
		t.Fatalf("check against own certificate = %v", err)
	}
}
