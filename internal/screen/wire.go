// Package screen sends a Mac's screen over a connection.
//
// Both ends send messages, each a byte that says what it is, the length of
// the rest as four bytes, and the rest. The Mac being shown sends its size
// first and then frames, and why if it has to stop. The viewer acknowledges
// each frame it has shown, which is how the other end knows how much the
// network can take, and asks for a fresh start if it loses its place.
package screen

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/0xdsqr/charon/internal/video"
)

const (
	msgSize  = 'S' // JSON of a video.Size
	msgFrame = 'F' // when captured, delay, length of the config, config, data
	msgError = 'E' // text for the person watching
	msgAck   = 'A' // when captured
	msgKey   = 'K' // nothing

	headLen   = 5
	frameHead = 8 + 4 + 4
	maxFrame  = 32 << 20
	maxText   = 4 << 10
)

var errMalformed = errors.New("screen: the other end sent something malformed")

func head(kind byte, n int) []byte {
	return binary.BigEndian.AppendUint32(append(make([]byte, 0, headLen+frameHead), kind), uint32(n))
}

func writeSize(w io.Writer, s video.Size) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = w.Write(append(head(msgSize, len(b)), b...))
	return err
}

func writeError(w io.Writer, err error) error {
	s := err.Error()
	s = s[:min(len(s), maxText)]
	_, e := w.Write(append(head(msgError, len(s)), s...))
	return e
}

// writeFrame sends a frame, and how long the last one acknowledged took in
// microseconds.
func writeFrame(w io.Writer, p video.Packet, delay uint32) error {
	n := frameHead + len(p.Config) + len(p.Data)
	if n > maxFrame {
		return fmt.Errorf("screen: a frame of %d bytes is too large", n)
	}
	b := make([]byte, 0, headLen+n)
	b = append(b, head(msgFrame, n)...)
	b = binary.BigEndian.AppendUint64(b, uint64(p.Time))
	b = binary.BigEndian.AppendUint32(b, delay)
	b = binary.BigEndian.AppendUint32(b, uint32(len(p.Config)))
	b = append(append(b, p.Config...), p.Data...)
	_, err := w.Write(b)
	return err
}

func writeAck(w io.Writer, time int64) error {
	_, err := w.Write(binary.BigEndian.AppendUint64(head(msgAck, 8), uint64(time)))
	return err
}

func writeKey(w io.Writer) error {
	_, err := w.Write(head(msgKey, 0))
	return err
}

// read returns the next message, whose body may be up to most bytes long.
func read(r io.Reader, most int) (kind byte, body []byte, err error) {
	var h [headLen]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if uint64(n) > uint64(most) {
		return 0, nil, errMalformed
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return h[0], body, err
}

func parseFrame(b []byte) (p video.Packet, delay uint32, err error) {
	if len(b) < frameHead {
		return p, 0, errMalformed
	}
	p.Time, delay = int64(binary.BigEndian.Uint64(b)), binary.BigEndian.Uint32(b[8:])
	n := binary.BigEndian.Uint32(b[12:])
	b = b[frameHead:]
	if uint64(n) > uint64(len(b)) {
		return p, 0, errMalformed
	}
	p.Config, p.Data = b[:n:n], b[n:]
	return p, delay, nil
}
