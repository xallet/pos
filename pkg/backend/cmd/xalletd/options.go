package main

import (
	"errors"
	"flag"
	"io"
	"net"
	"strings"
)

type startupOptions struct {
	root, dataRoot, ipcRoot, bind, keyProvider string
}

func parseStartupOptions(args []string, getenv func(string) string, defaultDataRoot string, output io.Writer) (startupOptions, error) {
	value := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}
	o := startupOptions{
		root: value("XALLET_ROOT", "."), dataRoot: value("XALLET_DATA_ROOT", ""),
		ipcRoot: value("XALLET_IPC_ROOT", ""), keyProvider: value("XALLET_NODE_KEY_PROVIDER", "platform"),
		bind: value("XALLET_BIND", net.JoinHostPort("127.0.0.1", value("PORT", "8090"))),
	}
	f := flag.NewFlagSet("xalletd", flag.ContinueOnError)
	f.SetOutput(output)
	f.StringVar(&o.root, "root", o.root, "installation and registry root")
	f.StringVar(&o.dataRoot, "data-root", o.dataRoot, "durable per-user data root")
	f.StringVar(&o.ipcRoot, "ipc-root", o.ipcRoot, "private IPC root (defaults to data root)")
	f.StringVar(&o.bind, "bind", o.bind, "HTTP listener address")
	f.StringVar(&o.keyProvider, "node-key-provider", o.keyProvider, "platform or explicitly selected file key custody")
	if err := f.Parse(args); err != nil {
		return startupOptions{}, err
	}
	if f.NArg() != 0 {
		return startupOptions{}, errors.New("xalletd does not accept positional arguments")
	}
	explicitRoot := strings.TrimSpace(getenv("XALLET_ROOT")) != ""
	f.Visit(func(v *flag.Flag) {
		if v.Name == "root" {
			explicitRoot = true
		}
	})
	if strings.TrimSpace(o.root) == "" || strings.TrimSpace(o.bind) == "" {
		return startupOptions{}, errors.New("root and bind must not be empty")
	}
	if o.dataRoot == "" {
		if explicitRoot {
			o.dataRoot = o.root
		} else {
			o.dataRoot = defaultDataRoot
		}
	}
	if o.ipcRoot == "" {
		o.ipcRoot = o.dataRoot
	}
	o.keyProvider = strings.ToLower(strings.TrimSpace(o.keyProvider))
	switch o.keyProvider {
	case "platform", "file", "file-development":
	default:
		return startupOptions{}, errors.New("unsupported node key provider")
	}
	return o, nil
}
