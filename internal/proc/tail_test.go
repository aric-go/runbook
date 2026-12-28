package proc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFollowPartialLineAndAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if err := os.WriteFile(path, []byte("line-1\nline-2\nline-3\npartial-"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Follow(FollowOptions{
			Path:     path,
			Lines:    2,
			Out:      &buf,
			Ctx:      ctx,
			Interval: 20 * time.Millisecond,
		})
	}()

	time.Sleep(60 * time.Millisecond)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("done\nnext\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	time.Sleep(60 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	want := "line-3\npartial-\npartial-done\nnext\n"
	if got := buf.String(); got != want {
		t.Errorf("Follow output = %q, want %q", got, want)
	}
}
