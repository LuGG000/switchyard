package question

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestReadReturnsOneLineAndLeavesTheRest(t *testing.T) {
	in := strings.NewReader("y\nrest\n")
	for _, want := range []string{"y\n", "rest\n", ""} {
		got, err := Read(context.Background(), in, io.Discard, 0)
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
}

func TestReadTimesOut(t *testing.T) {
	in, w := io.Pipe()
	defer func() { _ = w.Close() }()
	_, err := Read(context.Background(), in, io.Discard, 10*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}
