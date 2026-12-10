package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuelj1519/go-template/template/internal/text"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		wantOut string
		wantErr error
	}{
		{"single arg", []string{"  Hello\tWORLD  "}, "hello world\n", nil},
		{"multiple args", []string{"Hello", "WORLD"}, "hello world\n", nil},
		{"empty input", nil, "", text.ErrEmpty},
		{"whitespace only", []string{"\u2003"}, "", text.ErrEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			err := run(context.Background(), tc.args, &stdout)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("run(%v) error = %v; want %v", tc.args, err, tc.wantErr)
			}
			if stdout.String() != tc.wantOut {
				t.Fatalf("run(%v) stdout = %q; want %q", tc.args, stdout.String(), tc.wantOut)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"--version"}, &stdout); err != nil {
		t.Fatalf("run(--version) error = %v", err)
	}
	if strings.TrimSpace(stdout.String()) == "" {
		t.Fatal("run(--version) printed empty version")
	}
}

func TestRunCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout bytes.Buffer
	if err := run(ctx, []string{"Hello"}, &stdout); !errors.Is(err, context.Canceled) {
		t.Fatalf("run(canceled) error = %v; want %v", err, context.Canceled)
	}
}

func TestRunWriteFailure(t *testing.T) {
	writeErr := errors.New("write failed")
	err := run(context.Background(), []string{"Hello"}, failingWriter{err: writeErr})
	if !errors.Is(err, writeErr) {
		t.Fatalf("run(failingWriter) error = %v; want %v", err, writeErr)
	}
}
