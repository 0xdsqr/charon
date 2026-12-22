package term

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/0xdsqr/charon/internal/vt"
	"github.com/0xdsqr/gesso/input"
)

func run(t *testing.T, cmd *exec.Cmd) (*Session, func(want string), chan error) {
	t.Helper()
	if os.Getenv(vt.Library) == "" {
		t.Skip(vt.Library + " does not say where libghostty-vt is")
	}
	changed, ended := make(chan struct{}, 1), make(chan error, 1)
	s, err := Start(cmd, 40, 6, DefaultLook(), func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, func(err error) { ended <- err })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	wait := func(want string) {
		t.Helper()
		var got string
		late := time.After(10 * time.Second)
		for {
			s.Read(func(rows []vt.Row, _ vt.Cursor) {
				var b strings.Builder
				for _, r := range rows {
					for _, c := range r.Cells {
						b.WriteString(c.Text)
					}
					b.WriteByte('\n')
				}
				got = b.String()
			})
			if strings.Contains(got, want) {
				return
			}
			select {
			case <-changed:
			case <-late:
				t.Fatalf("no %q in\n%s", want, got)
			}
		}
	}
	return s, wait, ended
}

func typed(s *Session, text string) {
	for _, r := range text {
		s.Key(input.Event{Kind: input.KeyDown, Key: input.Key(r), Text: string(r)})
	}
	s.Key(input.Event{Kind: input.KeyDown, Key: input.KeyEnter, Code: input.CodeEnter, Text: "\r"})
}

func TestSession(t *testing.T) {
	s, wait, ended := run(t, exec.Command("/bin/sh", "-c", `printf ready; read x; echo "[$x]"; read y; stty size; tty >/dev/null && echo "$TERM"; read z; exit 3`))
	wait("ready")
	typed(s, "héllo")
	wait("[héllo]")
	s.Resize(50, 9, 8, 16)
	typed(s, "")
	wait("9 50")
	wait("xterm-256color")
	typed(s, "")
	select {
	case err := <-ended:
		if Failure(err) != "3" {
			t.Errorf("ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("did not end")
	}
	wait("xterm-256color") // still there to read
}

func TestCloseEndsTheProgram(t *testing.T) {
	s, wait, ended := run(t, exec.Command("/bin/sh", "-c", "echo up; sleep 60"))
	wait("up")
	s.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("still running")
	}
	s.Read(func([]vt.Row, vt.Cursor) { t.Error("there is still a terminal") })
}

func TestLook(t *testing.T) {
	l := DefaultLook()
	l.read(strings.NewReader(`
# a comment = 1
font-family = "Some Mono"
font-family = Another
font-size = 20
background = #1f1b18
foreground = nonsense
palette = 1=#c97b63
palette = 99=#ffffff
cursor-color = f0c674
macos-option-as-alt = left
keybind = ctrl+shift+c=copy_to_clipboard
`))
	if l.Font != "Some Mono" || l.Size != 20 || !l.OptionAsAlt {
		t.Errorf("%+v", l)
	}
	if l.Background != (vt.RGB{R: 0x1f, G: 0x1b, B: 0x18}) || l.Foreground != DefaultLook().Foreground || *l.Cursor != (vt.RGB{R: 0xf0, G: 0xc6, B: 0x74}) {
		t.Errorf("colours %+v", l.Look)
	}
	if len(l.Palette) != 16 || l.Palette[1] != (vt.RGB{R: 0xc9, G: 0x7b, B: 0x63}) || l.Palette[2] != ansi()[2] {
		t.Errorf("palette %v", l.Palette)
	}
}

func TestSSH(t *testing.T) {
	if a := SSH("-oProxyCommand=evil").Args; a[len(a)-2] != "--" {
		t.Errorf("a host could be an option: %q", a)
	}
}

func TestFont(t *testing.T) {
	if p := fontPath("Menlo", "Regular"); !strings.Contains(p, "Menlo") {
		t.Errorf("Menlo is at %q", p)
	}
	if p := fontPath("No Such Font At All", "Regular"); p != "" {
		t.Errorf("found %q", p)
	}
	if p := fontPath("Menlo", "Sideways"); p != "" {
		t.Errorf("found %q", p)
	}
}
