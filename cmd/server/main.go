package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/ohlao/ohlao-ops/backend/appserver"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "rotate-secret" {
		runRotateSecretCLI(os.Args[2:])
		return
	}

	configPath := flag.String("config", "", "path to config.yaml (optional; env vars also supported)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := appserver.Run(ctx, appserver.Options{
		ConfigPath: *configPath,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func runRotateSecretCLI(args []string) {
	fs := flag.NewFlagSet("rotate-secret", flag.ExitOnError)
	configPath := fs.String("config", "", "path to config.yaml (optional; env vars also supported)")
	oldSecret := fs.String("old-secret", os.Getenv("OLD_APP_SECRET"), "current APP_SECRET (or set OLD_APP_SECRET)")
	newSecret := fs.String("new-secret", os.Getenv("NEW_APP_SECRET"), "new APP_SECRET (or set NEW_APP_SECRET)")
	dryRun := fs.Bool("dry-run", false, "verify all ciphertexts without writing changes")
	_ = fs.Parse(args)

	report, err := appserver.RunRotateSecret(appserver.RotateSecretOptions{
		ConfigPath: *configPath,
		OldSecret:  *oldSecret,
		NewSecret:  *newSecret,
		DryRun:     *dryRun,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "rotate-secret failed: %v\n", err)
		os.Exit(1)
	}
	out, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(out))
}
