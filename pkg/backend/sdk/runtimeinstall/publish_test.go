package runtimeinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestPublishRejectsSharedWritableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses ACLs, not Unix permission bits")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := Publish(testConfig("linux"), dir); err == nil {
		t.Fatal("shared writable directory accepted")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("rejected directory was modified")
	}
}

func TestPublishConcurrentConflictingDefinitions(t *testing.T) {
	dir := t.TempDir()
	type outcome struct {
		config      Config
		publication Publication
		err         error
	}
	results := make(chan outcome, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		c := testConfig("linux")
		c.Port = 18090 + i
		wg.Add(1)
		go func(c Config) { defer wg.Done(); p, err := Publish(c, dir); results <- outcome{c, p, err} }(c)
	}
	wg.Wait()
	close(results)
	winners := 0
	for result := range results {
		if result.err != nil {
			continue
		}
		winners++
		if !result.publication.Created {
			t.Fatal("conflicting publication reported reuse")
		}
		want, err := Render(result.config)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(result.publication.Path)
		if err != nil || string(got) != want.Content {
			t.Fatal("published content does not match winner")
		}
	}
	if winners != 1 {
		t.Fatalf("got %d winners", winners)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("staging files leaked")
	}
}

func TestPublishIsIdempotentWithoutReplacement(t *testing.T) {
	c := testConfig("linux")
	dir := t.TempDir()
	first, err := Publish(c, dir)
	if err != nil || !first.Created {
		t.Fatalf("first publish: %+v %v", first, err)
	}
	second, err := Publish(c, dir)
	if err != nil || second.Created || second.Path != first.Path {
		t.Fatalf("second publish: %+v %v", second, err)
	}
	before, _ := os.ReadFile(first.Path)
	c.Port = 18092
	if _, err := Publish(c, dir); err == nil {
		t.Fatal("different definition replaced")
	}
	after, _ := os.ReadFile(first.Path)
	if string(before) != string(after) {
		t.Fatal("existing definition changed")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal("temporary file leaked")
	}
}

func TestPublishConcurrentSameDefinition(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	results := make(chan Publication, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, err := Publish(testConfig("linux"), dir)
			if err != nil {
				t.Error(err)
			}
			results <- value
		}()
	}
	wg.Wait()
	close(results)
	created := 0
	for result := range results {
		if result.Created {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("created %d definitions", created)
	}
}

func TestPublishPreservesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "xalletd.service")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	if _, err := Publish(testConfig("linux"), dir); err == nil {
		t.Fatal("symlink accepted")
	}
	value, err := os.ReadFile(target)
	if err != nil || string(value) != "untouched" {
		t.Fatal("symlink target changed")
	}
}
