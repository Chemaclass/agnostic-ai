//go:build !darwin || !cgo

package main

// sayAloud says nothing here: the page gives the sentence to the screen reader.
func sayAloud(string) bool { return false }
