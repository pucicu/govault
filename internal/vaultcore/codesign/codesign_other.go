//go:build !darwin

package codesign

import "net"

// SelfLeaf is unsupported outside macOS.
func SelfLeaf() ([]byte, error) { return nil, ErrUnsupported }

// PeerAuditToken is unsupported outside macOS.
func PeerAuditToken(*net.UnixConn) ([]byte, error) { return nil, ErrUnsupported }

// CheckAuditToken is unsupported outside macOS.
func CheckAuditToken([]byte, string) error { return ErrUnsupported }
