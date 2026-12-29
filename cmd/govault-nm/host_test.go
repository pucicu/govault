package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/txchen/govault/internal/nativemsg"
	"github.com/txchen/govault/internal/vaultcore/crypto"
	"github.com/txchen/govault/internal/vaultcore/keyring"
	"github.com/txchen/govault/internal/vaultcore/store"
)

// exchange sends reqs to a host on dir and returns its responses.
func exchange(t *testing.T, dir string, reqs ...any) []map[string]any {
	t.Helper()
	var in, out bytes.Buffer
	for _, r := range reqs {
		if err := nativemsg.Write(&in, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := newTestHost(dir).serve(&in, &out); err != nil {
		t.Fatalf("serve: %v", err)
	}
	var resps []map[string]any
	for out.Len() > 0 {
		var m map[string]any
		if err := nativemsg.Read(&out, &m); err != nil {
			t.Fatal(err)
		}
		resps = append(resps, m)
	}
	return resps
}

func TestPingEchoesIDAndVersion(t *testing.T) {
	r := exchange(t, t.TempDir(), map[string]any{"id": 1, "type": "ping"}, map[string]any{"id": "two", "type": "ping"})
	if len(r) != 2 || r[0]["id"] != 1.0 || r[1]["id"] != "two" {
		t.Fatalf("responses %v", r)
	}
	if res := r[0]["result"].(map[string]any); res["version"] != float64(version) {
		t.Fatalf("result %v", res)
	}
}

func TestStatusListsAccountsWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	fs := store.NewFileStore(dir)
	synced := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for _, s := range []*store.Snapshot{
		{AccountID: "acct-old", Email: "old@example.com", ServerURL: "https://old.example", KDF: crypto.KDFConfig{Type: crypto.KDFPBKDF2, Iterations: 600000}, ProtectedKey: "2.secret|key|mac", RawSyncJSON: json.RawMessage(`{}`)},
		{AccountID: "acct-new", Email: "alice@example.com", ServerURL: "https://vault.example", KDF: crypto.KDFConfig{Type: crypto.KDFPBKDF2, Iterations: 600000}, ProtectedKey: "2.secret|key|mac", LastSyncAt: synced, RawSyncJSON: json.RawMessage(`{}`)},
	} {
		if err := fs.SaveSnapshot(s); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r := exchange(t, dir, map[string]any{"id": 1, "type": "status"})
	raw, _ := json.Marshal(r[0])
	if strings.Contains(string(raw), "secret") {
		t.Fatalf("status leaks the protected key: %s", raw)
	}
	res := r[0]["result"].(map[string]any)
	accts := res["accounts"].([]any)
	if res["locked"] != true || len(accts) != 2 {
		t.Fatalf("status %s", raw)
	}
	first := accts[0].(map[string]any)
	if first["id"] != "acct-new" || first["email"] != "alice@example.com" || first["server"] != "https://vault.example" || first["lastSync"] != "2026-12-28T10:00:00Z" {
		t.Fatalf("newest account %v", first)
	}
	if _, ok := accts[1].(map[string]any)["lastSync"]; ok {
		t.Fatal("an account never synced reports a sync time")
	}
}

func TestStatusWithoutDataDir(t *testing.T) {
	r := exchange(t, t.TempDir()+"/missing", map[string]any{"id": 1, "type": "status"})
	if accts := r[0]["result"].(map[string]any)["accounts"].([]any); len(accts) != 0 {
		t.Fatalf("accounts %v", accts)
	}
}

func TestUnknownTypeIsAnError(t *testing.T) {
	r := exchange(t, t.TempDir(), map[string]any{"id": 3, "type": strings.Repeat("x", 100)})
	e := r[0]["error"].(map[string]any)
	if r[0]["id"] != 3.0 || e["code"] != "unknown_type" || len(e["message"].(string)) > 80 {
		t.Fatalf("response %v", r[0])
	}
}

func TestBadFrameEndsTheSession(t *testing.T) {
	in := bytes.NewBuffer(binary.LittleEndian.AppendUint32(nil, nativemsg.MaxRequest+1))
	var out bytes.Buffer
	if err := newTestHost(t.TempDir()).serve(in, &out); err == nil {
		t.Fatal("serve accepted an oversized frame")
	}
	var m map[string]any
	if err := nativemsg.Read(&out, &m); err != nil || m["error"].(map[string]any)["code"] != "bad_request" {
		t.Fatalf("answer %v, %v", m, err)
	}
}

func newTestHost(dir string) *host {
	return &host{dataDir: dir, vault: &vault{dataDir: dir, kr: keyring.NewMemory(), now: time.Now, auth: func(string) error { return errTouchIDUnavailable }}}
}
