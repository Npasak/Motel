//go:build !windows

package singleinstance

// Acquire is a no-op on non-Windows platforms.
func Acquire(_ string) (func(), bool, error) {
	return func() {}, false, nil
}
