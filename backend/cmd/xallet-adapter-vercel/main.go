package main

import (
	"os"

	"github.com/akive/xallet/backend/internal/adaptercomponent"
	"github.com/akive/xallet/backend/internal/adapterprotocol"
)

func main() {
	handler := adaptercomponent.NewHandler(adaptercomponent.Config{
		Provider:     "vercel",
		DeployBinary: "npx",
		DeployArgs:   []string{"vercel", "deploy", "--yes"},
		RemoveBinary: func(string) string { return "npx" },
		RemoveArgs: func(project string) []string {
			return []string{"vercel", "remove", project, "--yes"}
		},
	})
	if err := adapterprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
