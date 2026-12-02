//go:build !windows

package main

import "context"

func runDesktopWindow(ctx context.Context, baseURL, profileDir string, stop func(), serverErrCh <-chan error) {
	launchChromiumAppWindow(baseURL, profileDir, stop)
	select {
	case <-ctx.Done():
	case <-serverErrCh:
	}
}

func focusExistingDesktopWindow(_ string) bool {
	return false
}
