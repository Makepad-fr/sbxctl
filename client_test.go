package sbxctl_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Makepad-fr/sbxctl"
)

func TestClientRejectsInvalidInput(t *testing.T) {
	if _, err := sbxctl.NewClient(sbxctl.Endpoint{Socket: "relative.sock"}); err == nil {
		t.Fatal("NewClient accepted a relative socket")
	}
	var uninitialized sbxctl.Client
	if _, err := uninitialized.List(t.Context()); err == nil {
		t.Fatal("List accepted an uninitialized Client")
	}
	client, err := sbxctl.NewClient(sbxctl.Endpoint{Socket: "/tmp/example.sock"})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {""}} {
		if code, err := client.Run(t.Context(), args, sbxctl.RunOptions{}); code != 1 || err == nil {
			t.Fatalf("Run accepted %q: code %d, error %v", args, code, err)
		}
	}
	if code, err := client.Run(t.Context(), []string{"true"}, sbxctl.RunOptions{Timeout: -time.Second}); code != 1 || err == nil {
		t.Fatalf("Run accepted a negative timeout: code %d, error %v", code, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.List(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("List returned %v for a canceled context", err)
	}
	if code, err := client.Run(ctx, []string{"true"}, sbxctl.RunOptions{}); code != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("Run with a canceled context: code %d, error %v", code, err)
	}
}
