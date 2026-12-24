package main

import (
	"context"
	"os"

	"aip/internal/app"
	"aip/internal/cli"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	svc := app.New(ctx)
	code := cli.Main(cli.NewEnv(svc), os.Args[1:])
	cancel()
	os.Exit(code)
}
