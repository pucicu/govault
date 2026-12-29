// Package codesign checks code signatures of this and of peer processes,
// so the GoVault app hands its vault key only to a browser helper signed
// with the same certificate.
package codesign

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrUnsigned means the process has no certificate signature (ad hoc
	// or none); there is nothing to compare a peer against.
	ErrUnsigned = errors.New("codesign: not signed with a certificate")
	// ErrRejected means the peer does not meet the requirement.
	ErrRejected = errors.New("codesign: peer does not meet the requirement")
	// ErrUnsupported means the platform cannot check signatures.
	ErrUnsupported = errors.New("codesign: not supported on this platform")
)

// SameSignerRequirement is the code requirement for a program with
// identifier whose signing certificate is leaf (its SHA-1, as codesign
// prints it in "certificate leaf = H\"…\"").
func SameSignerRequirement(identifier string, leaf []byte) (string, error) {
	if identifier == "" || strings.ContainsAny(identifier, "\"\\") || len(leaf) != 20 {
		return "", fmt.Errorf("codesign: bad requirement input")
	}
	return fmt.Sprintf("identifier %q and certificate leaf = H\"%x\"", identifier, leaf), nil
}
