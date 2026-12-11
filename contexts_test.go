package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestContextStore(t *testing.T) {
	store := contextStore(filepath.Join(t.TempDir(), "sandbox-context"))
	empty, err := store.list()
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty list: %v %v", empty, err)
	}
	for _, name := range []string{"z", "a"} {
		if err := store.create(name, endpointConfig{Socket: "/tmp/" + name + ".sock"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.use("z"); err != nil {
		t.Fatal(err)
	}
	if err := store.use("missing"); err == nil {
		t.Fatal("unknown context selected")
	}
	got, err := store.list()
	if err != nil || len(got) != 2 || got[0].Name != "a" || got[0].Active || got[1].Name != "z" || !got[1].Active {
		t.Fatalf("list: %+v %v", got, err)
	}
	for _, file := range []string{"z.json", "current"} {
		info, err := os.Stat(filepath.Join(string(store), file))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("permissions: %v %v", info, err)
		}
	}
	for _, tc := range [][3]string{{"a", "b", "a"}, {"", "b", "b"}, {"", "", "z"}} {
		selected, err := selectedContext(store, tc[0], tc[1])
		if err != nil || selected != tc[2] {
			t.Fatalf("selection: %s %v", selected, err)
		}
	}
}

func TestStoreConcurrentDuplicate(t *testing.T) {
	store := contextStore(filepath.Join(t.TempDir(), "sandbox-context"))
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Go(func() { results <- store.create("one", endpointConfig{Socket: "/tmp/one.sock"}) })
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !strings.Contains(err.Error(), "already exists") {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful creates: %d", successes)
	}
	configs, err := store.list()
	if err != nil || len(configs) != 1 || configs[0].Socket != "/tmp/one.sock" {
		t.Fatalf("configs: %+v %v", configs, err)
	}
}

func TestInvalidContext(t *testing.T) {
	store := contextStore(t.TempDir())
	for _, name := range []string{"../outside", "-option", "a/b", ""} {
		if err := store.create(name, endpointConfig{Socket: "/tmp/s.sock"}); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	for _, socket := range []string{"", "relative/path", "unix:///tmp/s", "/tmp/s\nother"} {
		if err := store.create("valid", endpointConfig{Socket: socket}); err == nil {
			t.Fatalf("accepted %q", socket)
		}
	}
	if err := os.WriteFile(filepath.Join(string(store), "invalid.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.read("invalid"); err == nil || !strings.Contains(err.Error(), "read context") {
		t.Fatalf("error: %v", err)
	}
}
