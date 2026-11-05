//go:build !linux

package studio

// The hosted deployment is Linux; fail closed elsewhere.
func dubbingReadOnlyMount(string) bool { return false }
