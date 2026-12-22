package screen

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// short returns a path short enough for a socket.
func short(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "charon")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s", "screen.sock")
}

// pair returns the two ends of a TCP connection.
func pair(t *testing.T) (host, viewer net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if viewer, err = net.Dial("tcp", l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if host, err = l.Accept(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close(); _ = viewer.Close() })
	_ = viewer.SetDeadline(time.Now().Add(5 * time.Second))
	return host, viewer
}

func helper(t *testing.T, show func(context.Context, net.Conn) error) string {
	t.Helper()
	path := short(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- offer(ctx, path, t.Logf, show) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	for range 500 {
		if info, err := os.Stat(path); err == nil {
			if p := info.Mode().Perm(); p&0o077 != 0 {
				t.Errorf("others may use the socket: %v", p)
			}
			return path
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the helper did not start")
	return ""
}

func TestHand(t *testing.T) {
	path := helper(t, func(_ context.Context, c net.Conn) error {
		_, err := io.Copy(c, io.LimitReader(c, 5)) // what the viewer says comes back
		return err
	})
	for range 3 {
		host, viewer := pair(t)
		done := make(chan error, 1)
		go func() {
			done <- Hand(t.Context(), path, host, host)
			_ = host.Close()
		}()
		if _, err := viewer.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(viewer); err != nil || string(b) != "hello" {
			t.Errorf("got %q, %v", b, err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestHandStops(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	path := helper(t, func(ctx context.Context, _ net.Conn) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil
	})
	host, _ := pair(t)
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	if err := Hand(ctx, path, host, host); err != nil {
		t.Error(err)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Error("the helper went on")
	}
}
