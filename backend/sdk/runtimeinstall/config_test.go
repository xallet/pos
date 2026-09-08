package runtimeinstall

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func testConfig(platform string) Config {
	return Config{Platform: platform, Executable: "/opt/Xallet/xalletd", Root: "/opt/Xallet", DataRoot: "/users/example/state", IPCRoot: "/users/example/ipc"}
}

func TestRenderServiceRootsAndIdentity(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		c := testConfig(platform)
		d, err := Render(c)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{c.Root, c.DataRoot, c.IPCRoot, "XALLET_IPC_ROOT", "127.0.0.1:8090"} {
			if !strings.Contains(d.Content, value) {
				t.Fatalf("missing %s", value)
			}
		}
		custody := `Environment="XALLET_NODE_KEY_PROVIDER=platform"`
		if platform == "darwin" {
			custody = `<key>XALLET_NODE_KEY_PROVIDER</key><string>platform</string>`
		}
		if !strings.Contains(d.Content, custody) {
			t.Fatal("default platform custody is not pinned")
		}
		again, _ := Render(c)
		if d != again {
			t.Fatal("nondeterministic rendering")
		}
		if platform == "darwin" && d.Name != "com.xallet.runtime.plist" {
			t.Fatal("changed LaunchAgent identity")
		}
		if platform == "linux" && d.Name != "xalletd.service" {
			t.Fatal("changed systemd identity")
		}
		c.KeyProvider = "file"
		c.IPCRoot = ""
		d, err = Render(c)
		custody = strings.ReplaceAll(custody, "platform", "file")
		if err != nil || !strings.Contains(d.Content, custody) {
			t.Fatal("explicit custody missing")
		}
	}
}

func TestRenderRejectsUnsafeConfiguration(t *testing.T) {
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Executable = "relative" },
		func(c *Config) { c.Root = "/root\nExecStart=/other" },
		func(c *Config) { c.DataRoot = "/root\x00" },
		func(c *Config) { c.Port = 80 },
		func(c *Config) { c.KeyProvider = "unknown" },
		func(c *Config) { c.Platform = "windows" },
	} {
		c := testConfig("linux")
		mutate(&c)
		if _, err := Render(c); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}

func TestRenderEscapesStructuredValues(t *testing.T) {
	c := testConfig("darwin")
	c.Root = `/tmp/a&<b>"`
	d, err := Render(c)
	if err != nil {
		t.Fatal(err)
	}
	decoder := xml.NewDecoder(strings.NewReader(d.Content))
	found := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if text, ok := token.(xml.CharData); ok && string(text) == c.Root {
			found = true
		}
	}
	if !found {
		t.Fatal("XML lost original path")
	}
	c = testConfig("linux")
	c.Executable = `/tmp/space and %name/$binary`
	d, err = Render(c)
	if err != nil || !strings.Contains(d.Content, `ExecStart="/tmp/space and %%name/$$binary"`) {
		t.Fatal("systemd expansion not escaped")
	}
}
