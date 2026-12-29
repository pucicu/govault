package pending

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// xorSealer stands in for the user key: it is enough to show the files
// do not hold the plain text.
type xorSealer struct{ fail bool }

func (s xorSealer) SealLocal(p []byte) (string, error) {
	b := bytes.Clone(p)
	for i := range b {
		b[i] ^= 0x5a
	}
	return string(b), nil
}

func (s xorSealer) OpenLocal(v string) ([]byte, error) {
	if s.fail {
		return nil, errors.New("wrong key")
	}
	sealed, _ := s.SealLocal([]byte(v))
	return []byte(sealed), nil
}

func TestAddListRemove(t *testing.T) {
	dir := t.TempDir()
	q, err := New(dir, "acct-1")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := q.List(xorSealer{}); err != nil || len(got) != 0 {
		t.Fatalf("empty queue = %v, %v", got, err)
	}
	first, err := q.Add(xorSealer{}, Login{Name: "a.example", Username: "ada", Password: "s3cret", URI: "https://a.example/", Created: time.Unix(1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Add(xorSealer{}, Login{Name: "b.example", Created: time.Unix(2, 0)}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "browser-pending", "acct-1", first+".json"))
	if strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "ada") {
		t.Fatalf("file holds plain text: %s", raw)
	}
	got, err := q.List(xorSealer{})
	if err != nil || len(got) != 2 || got[0].ID != first || got[0].Password != "s3cret" || got[1].Name != "b.example" {
		t.Fatalf("list = %+v, %v", got, err)
	}
	if err := q.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := q.Remove(first); err != nil {
		t.Fatalf("second remove: %v", err)
	}
	if got, _ := q.List(xorSealer{}); len(got) != 1 {
		t.Fatalf("after remove = %+v", got)
	}
}

func TestUnreadableEntriesStay(t *testing.T) {
	q, _ := New(t.TempDir(), "acct")
	if _, err := q.Add(xorSealer{}, Login{Name: "x"}); err != nil {
		t.Fatal(err)
	}
	got, err := q.List(xorSealer{fail: true})
	if err == nil || len(got) != 0 {
		t.Fatalf("wrong key = %+v, %v", got, err)
	}
	if got, err := q.List(xorSealer{}); err != nil || len(got) != 1 {
		t.Fatalf("entry lost: %+v, %v", got, err)
	}
}

func TestRejectsPaths(t *testing.T) {
	for _, account := range []string{"", "../x", "a/b", "a.b"} {
		if _, err := New(t.TempDir(), account); !errors.Is(err, ErrBadID) {
			t.Errorf("account %q: %v", account, err)
		}
	}
	q, _ := New(t.TempDir(), "acct")
	if err := q.Remove("../../vault"); !errors.Is(err, ErrBadID) {
		t.Fatalf("remove outside = %v", err)
	}
}
