//go:build darwin

package codesign

import (
	"crypto/sha1"
	"fmt"
	"net"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const (
	kCFStringEncodingUTF8    = 0x08000100
	kSecCSSigningInformation = 1 << 1
	kSecCSDefaultFlags       = 0
	errSecCSUnsigned         = -67062
	errSecCSReqFailed        = -67050
	auditTokenSize           = 32
)

var (
	once    sync.Once
	loadErr error
	f       struct {
		CFRelease                      func(uintptr)
		CFDataCreate                   func(alloc uintptr, b *byte, n int) uintptr
		CFDataGetBytePtr               func(uintptr) *byte
		CFDataGetLength                func(uintptr) int
		CFDictionaryCreateMutable      func(alloc uintptr, capacity int, k, v uintptr) uintptr
		CFDictionarySetValue           func(d, k, v uintptr)
		CFDictionaryGetValue           func(d, k uintptr) uintptr
		CFArrayGetCount                func(uintptr) int
		CFArrayGetValueAtIndex         func(uintptr, int) uintptr
		CFStringCreateWithCString      func(alloc uintptr, s *byte, enc uint32) uintptr
		SecCodeCopySelf                func(flags uint32, code *uintptr) int32
		SecCodeCopyStaticCode          func(code uintptr, flags uint32, static *uintptr) int32
		SecCodeCopySigningInformation  func(static uintptr, flags uint32, info *uintptr) int32
		SecCodeCopyGuestWithAttributes func(host, attrs uintptr, flags uint32, guest *uintptr) int32
		SecRequirementCreateWithString func(text uintptr, flags uint32, req *uintptr) int32
		SecCodeCheckValidity           func(code uintptr, flags uint32, req uintptr) int32
		SecCertificateCopyData         func(cert uintptr) uintptr
	}
	c struct {
		keyCallbacks, valueCallbacks uintptr
		guestAudit, infoCertificates uintptr
	}
)

func load() error {
	once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = err
			return
		}
		sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			loadErr = err
			return
		}
		for name, fn := range map[string]any{
			"CFRelease": &f.CFRelease, "CFDataCreate": &f.CFDataCreate, "CFDataGetBytePtr": &f.CFDataGetBytePtr,
			"CFDataGetLength": &f.CFDataGetLength, "CFDictionaryCreateMutable": &f.CFDictionaryCreateMutable,
			"CFDictionarySetValue": &f.CFDictionarySetValue, "CFDictionaryGetValue": &f.CFDictionaryGetValue,
			"CFArrayGetCount": &f.CFArrayGetCount, "CFArrayGetValueAtIndex": &f.CFArrayGetValueAtIndex,
			"CFStringCreateWithCString": &f.CFStringCreateWithCString,
		} {
			purego.RegisterLibFunc(fn, cf, name)
		}
		for name, fn := range map[string]any{
			"SecCodeCopySelf": &f.SecCodeCopySelf, "SecCodeCopyStaticCode": &f.SecCodeCopyStaticCode,
			"SecCodeCopySigningInformation":  &f.SecCodeCopySigningInformation,
			"SecCodeCopyGuestWithAttributes": &f.SecCodeCopyGuestWithAttributes,
			"SecRequirementCreateWithString": &f.SecRequirementCreateWithString,
			"SecCodeCheckValidity":           &f.SecCodeCheckValidity, "SecCertificateCopyData": &f.SecCertificateCopyData,
		} {
			purego.RegisterLibFunc(fn, sec, name)
		}
		sym := func(lib uintptr, name string, deref bool) uintptr {
			addr, err := purego.Dlsym(lib, name)
			if err != nil {
				loadErr = err
				return 0
			}
			if deref {
				return **(**uintptr)(unsafe.Pointer(&addr))
			}
			return addr
		}
		c.keyCallbacks = sym(cf, "kCFTypeDictionaryKeyCallBacks", false)
		c.valueCallbacks = sym(cf, "kCFTypeDictionaryValueCallBacks", false)
		c.guestAudit = sym(sec, "kSecGuestAttributeAudit", true)
		c.infoCertificates = sym(sec, "kSecCodeInfoCertificates", true)
	})
	return loadErr
}

func cfString(s string) uintptr {
	b := append([]byte(s), 0)
	return f.CFStringCreateWithCString(0, &b[0], kCFStringEncodingUTF8)
}

func cfBytes(d uintptr) []byte {
	n := f.CFDataGetLength(d)
	if n == 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice(f.CFDataGetBytePtr(d), n)...)
}

// SelfLeaf returns the SHA-1 of the certificate that signed the running
// program, or ErrUnsigned for an ad-hoc signature.
func SelfLeaf() ([]byte, error) {
	if err := load(); err != nil {
		return nil, err
	}
	var code, static, info uintptr
	if st := f.SecCodeCopySelf(kSecCSDefaultFlags, &code); st != 0 {
		return nil, fmt.Errorf("codesign: SecCodeCopySelf: %d", st)
	}
	defer f.CFRelease(code)
	if st := f.SecCodeCopyStaticCode(code, kSecCSDefaultFlags, &static); st != 0 {
		return nil, fmt.Errorf("codesign: SecCodeCopyStaticCode: %d", st)
	}
	defer f.CFRelease(static)
	if st := f.SecCodeCopySigningInformation(static, kSecCSSigningInformation, &info); st != 0 {
		return nil, fmt.Errorf("codesign: SecCodeCopySigningInformation: %d", st)
	}
	defer f.CFRelease(info)
	certs := f.CFDictionaryGetValue(info, c.infoCertificates)
	if certs == 0 || f.CFArrayGetCount(certs) == 0 {
		return nil, ErrUnsigned
	}
	der := f.SecCertificateCopyData(f.CFArrayGetValueAtIndex(certs, 0))
	if der == 0 {
		return nil, ErrUnsigned
	}
	defer f.CFRelease(der)
	sum := sha1.Sum(cfBytes(der))
	return sum[:], nil
}

// PeerAuditToken returns the audit token of the process at the other end
// of conn. Unlike a process ID it cannot be reused by another process.
func PeerAuditToken(conn *net.UnixConn) ([]byte, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil, err
	}
	var token []byte
	var sockErr error
	err = raw.Control(func(fd uintptr) {
		// audit_token_t is eight 32-bit words. x/sys/unix has no getter
		// for it, but ICMPv6Filter has exactly that layout, and the
		// getter copies the kernel's bytes as they are.
		v, e := unix.GetsockoptICMPv6Filter(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERTOKEN)
		if e != nil {
			sockErr = e
			return
		}
		token = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(&v.Filt[0])), auditTokenSize)...)
	})
	if err != nil {
		return nil, err
	}
	return token, sockErr
}

// CheckAuditToken reports whether the process with the audit token is
// validly signed and meets requirement; ErrRejected if not.
func CheckAuditToken(token []byte, requirement string) error {
	if err := load(); err != nil {
		return err
	}
	if len(token) != auditTokenSize {
		return fmt.Errorf("codesign: bad audit token")
	}
	data := f.CFDataCreate(0, &token[0], len(token))
	defer f.CFRelease(data)
	attrs := f.CFDictionaryCreateMutable(0, 1, c.keyCallbacks, c.valueCallbacks)
	defer f.CFRelease(attrs)
	f.CFDictionarySetValue(attrs, c.guestAudit, data)
	var guest uintptr
	if st := f.SecCodeCopyGuestWithAttributes(0, attrs, kSecCSDefaultFlags, &guest); st != 0 {
		return fmt.Errorf("%w: no such process (%d)", ErrRejected, st)
	}
	defer f.CFRelease(guest)
	text := cfString(requirement)
	defer f.CFRelease(text)
	var req uintptr
	if st := f.SecRequirementCreateWithString(text, kSecCSDefaultFlags, &req); st != 0 {
		return fmt.Errorf("codesign: bad requirement (%d)", st)
	}
	defer f.CFRelease(req)
	if st := f.SecCodeCheckValidity(guest, kSecCSDefaultFlags, req); st != 0 {
		return fmt.Errorf("%w (%d)", ErrRejected, st)
	}
	return nil
}
