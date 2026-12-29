//go:build darwin

package main

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// laPolicyBiometrics is LAPolicyDeviceOwnerAuthenticationWithBiometrics:
// Touch ID only, as the GoVault app asks, with no fallback to the login
// password.
const laPolicyBiometrics = 1

var (
	laOnce sync.Once
	laErr  error
)

func loadLocalAuthentication() error {
	laOnce.Do(func() {
		for _, lib := range []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			"/System/Library/Frameworks/LocalAuthentication.framework/LocalAuthentication",
		} {
			if _, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
				laErr = err
				return
			}
		}
		if objc.GetClass("LAContext") == 0 {
			laErr = errors.New("LAContext is missing")
		}
	})
	return laErr
}

func sel(name string) objc.SEL { return objc.RegisterName(name) }

// nsString returns an autoreleased NSString holding s.
func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	id := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), unsafe.Pointer(&b[0]))
	runtime.KeepAlive(b)
	return id
}

// authenticate asks for Touch ID, showing reason, and waits for the
// answer. The prompt belongs to this process, so macOS names govault-nm.
func authenticate(reason string) error {
	if err := loadLocalAuthentication(); err != nil {
		return fmt.Errorf("%w: %v", errTouchIDUnavailable, err)
	}
	ctx := objc.ID(objc.GetClass("LAContext")).Send(sel("new"))
	if ctx == 0 {
		return errTouchIDUnavailable
	}
	defer ctx.Send(sel("release"))
	var nsErr objc.ID
	if !objc.Send[bool](ctx, sel("canEvaluatePolicy:error:"), laPolicyBiometrics, unsafe.Pointer(&nsErr)) {
		return touchIDError(nsErr)
	}
	done := make(chan error, 1)
	block := objc.NewBlock(func(_ objc.Block, success bool, err objc.ID) {
		if success {
			done <- nil
			return
		}
		done <- touchIDError(err)
	})
	defer block.Release()
	ctx.Send(sel("evaluatePolicy:localizedReason:reply:"), laPolicyBiometrics, nsString(reason), block)
	return <-done
}

// LAError codes, from LocalAuthentication's LAPublicDefines.h.
const (
	laErrorUserCancel           = -2
	laErrorUserFallback         = -3
	laErrorSystemCancel         = -4
	laErrorBiometryNotAvailable = -6
	laErrorBiometryNotEnrolled  = -7
	laErrorBiometryLockout      = -8
	laErrorAppCancel            = -9
)

func touchIDError(nsErr objc.ID) error {
	if nsErr == 0 {
		return errTouchIDFailed
	}
	switch code := objc.Send[int](nsErr, sel("code")); code {
	case laErrorUserCancel, laErrorUserFallback, laErrorSystemCancel, laErrorAppCancel:
		return errTouchIDCancelled
	case laErrorBiometryNotAvailable, laErrorBiometryNotEnrolled, laErrorBiometryLockout:
		return fmt.Errorf("%w (LAError %d)", errTouchIDUnavailable, code)
	default:
		return fmt.Errorf("%w (LAError %d)", errTouchIDFailed, code)
	}
}
