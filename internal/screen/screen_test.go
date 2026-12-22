package screen

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/video"
)

type fake struct {
	frames chan video.Packet
	acks   chan int64
	keys   chan struct{}
	end    chan error
}

func (f *fake) Next(ctx context.Context) (video.Packet, error) {
	select {
	case p := <-f.frames:
		return p, nil
	case err := <-f.end:
		return video.Packet{}, err
	case <-ctx.Done():
		return video.Packet{}, ctx.Err()
	}
}
func (f *fake) Ack(t int64) { f.acks <- t }
func (f *fake) Key()        { f.keys <- struct{}{} }

func TestStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	here, there := net.Pipe()
	src := &fake{make(chan video.Packet, 4), make(chan int64, 4), make(chan struct{}, 4), make(chan error, 1)}
	size := video.Size{Width: 30, Height: 19, PictureWidth: 32, PictureHeight: 24}
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, there, there, size, src) }()

	v := NewViewer(here, here)
	var got []video.Packet
	var sized video.Size
	watched := make(chan error, 1)
	go func() {
		watched <- v.Run(ctx, func(s video.Size) { sized = s }, func(p video.Packet) error {
			got = append(got, p)
			if string(p.Data) == "lost" {
				return errors.New("no key yet")
			}
			go v.Shown(p.Time)
			return nil
		})
	}()
	src.frames <- video.Packet{Time: 7, Config: []byte("conf"), Data: []byte("first")}
	if a := <-src.acks; a != 7 {
		t.Errorf("acknowledged %d, want 7", a)
	}
	src.frames <- video.Packet{Time: 8, Data: []byte("lost")}
	<-src.keys
	if a := <-src.acks; a != 8 {
		t.Errorf("acknowledged %d, want 8", a)
	}
	src.end <- errors.New("no one is there")
	if err := <-watched; err != Remote("no one is there") {
		t.Errorf("the viewer ended with %v", err)
	}
	<-served
	if sized != size || len(got) != 2 || !got[0].Key() || got[1].Key() || string(got[0].Data) != "first" {
		t.Errorf("got %+v and %+v", sized, got)
	}
}

func TestMalformed(t *testing.T) {
	for _, bad := range [][]byte{nil, make([]byte, frameHead-1), append(make([]byte, 12), 0, 0, 0, 1), append(make([]byte, 12), 0xff, 0xff, 0xff, 0xff, 1)} {
		if _, _, err := parseFrame(bad); err == nil {
			t.Errorf("%v was accepted as a frame", bad)
		}
	}
	if _, _, err := read(bytes.NewReader([]byte{'A', 0xff, 0xff, 0xff, 0xff}), 64); !errors.Is(err, errMalformed) {
		t.Errorf("a message of 4 GB gave %v", err)
	}
}

func FuzzParseFrame(f *testing.F) {
	f.Add(make([]byte, 40))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _, _ = parseFrame(b) })
}
