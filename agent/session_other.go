//go:build !windows

package main

// activeConsoleUser falls back to the agent's own account off Windows.
func activeConsoleUser() string {
	return currentUsername()
}
