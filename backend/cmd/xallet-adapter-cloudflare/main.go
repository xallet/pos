package main

import (
	"os"

	"github.com/akive/xallet/backend/internal/adaptercomponent"
	"github.com/akive/xallet/backend/internal/adapterprotocol"
)

func main() {
	handler := adaptercomponent.NewHandler(adaptercomponent.Config{
		Provider:     "cloudflare",
		DeployBinary: "npx",
		DeployArgs:   []string{"wrangler", "deploy"},
		RemoveBinary: func(string) string { return "npx" },
		RemoveArgs: func(project string) []string {
			return []string{"wrangler", "delete", "--name", project, "--force"}
		},
	})
	if err := adapterprotocol.Serve(os.Stdin, os.Stdout, handler.Handle); err != nil {
		os.Exit(1)
	}
}
