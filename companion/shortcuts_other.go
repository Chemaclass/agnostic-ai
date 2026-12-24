//go:build !linux

package main

func (s *shell) systemShortcuts() shortcuts { return libraryShortcuts{s.app.GlobalShortcut} }
