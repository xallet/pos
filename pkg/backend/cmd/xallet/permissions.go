package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

func commandPermissions(ctx context.Context, client *apiClient, args []string, stdout io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		writePermissionsUsage(stdout)
		return nil
	}
	if args[0] == "list" {
		if len(args) != 1 {
			return errors.New("usage: xallet permissions list")
		}
		return getAndWrite(ctx, client, "/v1/permissions", stdout)
	}
	switch args[0] {
	case "show", "approve", "reject", "enable", "disable", "revoke":
		if len(args) != 2 || strings.TrimSpace(args[1]) == "" || args[1] == "." || args[1] == ".." {
			return fmt.Errorf("usage: xallet permissions %s PERMISSION_ID", args[0])
		}
		path := "/v1/permissions/" + url.PathEscape(args[1])
		if args[0] == "show" {
			return getAndWrite(ctx, client, path, stdout)
		}
		return actionAndWrite(ctx, client, path+"/actions", args[0], nil, stdout)
	default:
		return fmt.Errorf("unknown permissions command %q", args[0])
	}
}

func writePermissionsUsage(writer io.Writer) {
	fmt.Fprint(writer, `Usage:
  xallet permissions list
  xallet permissions show PERMISSION_ID
  xallet permissions approve|reject PERMISSION_ID
  xallet permissions enable|disable|revoke PERMISSION_ID

Inspect the request before deciding. Actions return a durable Operation;
use operations show or wait to inspect its outcome. Disable is reversible;
revoke is terminal. Backend ownership and authorization rules always apply.
`)
}
