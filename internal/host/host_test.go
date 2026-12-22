package host

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/tailnet"
)

func serve(t *testing.T, peer tailnet.Peer, whoErr error) netip.AddrPort {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Owner: 7, Allow: []string{"Friend@example.com"}, Log: t.Logf,
		WhoIs: func(context.Context, netip.Addr) (tailnet.Peer, error) { return peer, whoErr },
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return netip.MustParseAddrPort(l.Addr().String())
}

func TestWhoGetsIn(t *testing.T) {
	for name, c := range map[string]struct {
		peer tailnet.Peer
		want error
	}{
		"owner":    {tailnet.Peer{User: 7, Login: "me@example.com"}, nil},
		"allowed":  {tailnet.Peer{User: 8, Login: "friend@example.com"}, nil},
		"stranger": {tailnet.Peer{User: 9, Login: "other@example.com"}, ErrRefused},
		"tagged":   {tailnet.Peer{Machine: "ci"}, ErrRefused},
	} {
		if err := check(t.Context(), serve(t, c.peer, nil)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestNobodyOwnsATaggedHost(t *testing.T) {
	if (&Server{}).allows(tailnet.Peer{}) {
		t.Error("a machine without a user got into a host without an owner")
	}
}

func TestUnidentifiedIsClosed(t *testing.T) {
	if err := check(t.Context(), serve(t, tailnet.Peer{User: 7}, errors.New("no idea"))); err == nil {
		t.Error("got in")
	}
}

func TestNotRunning(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := netip.MustParseAddrPort(l.Addr().String())
	_ = l.Close()
	if err := check(t.Context(), at); !errors.Is(err, ErrNotRunning) {
		t.Error(err)
	}
}

func TestLongGreetingIsDropped(t *testing.T) {
	c, err := net.Dial("tcp", serve(t, tailnet.Peer{User: 7}, nil).String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = io.WriteString(c, strings.Repeat("x", 2*greetingLimit))
	if b, _ := io.ReadAll(c); len(b) != 0 {
		t.Errorf("answered %q", b)
	}
}
