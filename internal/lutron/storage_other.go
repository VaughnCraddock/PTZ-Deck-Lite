//go:build !windows

package lutron

// Non-Windows builds use owner-only file permissions.
func protect(data []byte) ([]byte, error)   { return data, nil }
func unprotect(data []byte) ([]byte, error) { return data, nil }
