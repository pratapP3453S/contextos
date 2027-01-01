//go:build !windows

package cli

// hideCosDir is a no-op on POSIX systems where dotfiles are hidden by default.
func hideCosDir(string) error { return nil }
