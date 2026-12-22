//go:build !windows

package cli

func EnableTerminalColor() {
	// noop - linux needs no extra help
}
