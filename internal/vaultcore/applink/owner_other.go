//go:build !unix

package applink

import "os"

func ownedByMe(os.FileInfo) bool { return false }
