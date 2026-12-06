//go:build !unix

package cli

func canCreateIn(string) bool { return true }
