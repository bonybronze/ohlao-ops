//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
)

func runDesktopWindow(ctx context.Context, baseURL, profileDir string, stop func(), serverErrCh <-chan error) {
	mode := launchChromiumAppWindow(baseURL, profileDir, stop)
	switch mode {
	case windowModeFailed:
		fmt.Fprintf(os.Stderr, "ohlao-ops desktop could not open a browser window for %s\n", baseURL)
		return
	case windowModeFallbackBrowser:
		fmt.Fprintf(os.Stderr, "ohlao-ops desktop opened external browser at %s; press Ctrl+C or quit from web UI to stop\n", baseURL)
	}
	select {
	case <-ctx.Done():
	case <-serverErrCh:
	}
}

func focusExistingDesktopWindow(_ string) bool {
	return false
}
