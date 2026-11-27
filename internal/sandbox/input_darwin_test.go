package sandbox

import (
	"bytes"
	"io"
	"os"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestStoppedInputLeavesLaterInputForWhoeverReadsNext(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	var child lockedBuffer
	stop := copyInput(&child, r)
	if _, err := w.WriteString("first\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for child.String() != "first\n" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if child.String() != "first\n" {
		t.Fatalf("the child got %q", child.String())
	}
	stop()
	if _, err := w.WriteString("second\n"); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len("second\n"))
	if _, err := io.ReadFull(r, got); err != nil || string(got) != "second\n" {
		t.Errorf("after the child ended, the next reader got %q, %v", got, err)
	}
	if child.String() != "first\n" {
		t.Errorf("the ended child was sent %q", child.String())
	}
}

func TestInputThatIsNotAFileIsCopiedToo(t *testing.T) {
	var child lockedBuffer
	stop := copyInput(&child, bytes.NewBufferString("typed"))
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	for child.String() != "typed" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if child.String() != "typed" {
		t.Errorf("the child got %q", child.String())
	}
}
