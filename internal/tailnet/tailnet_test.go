package tailnet

import (
	"strings"
	"testing"
)

const sample = `{
 "BackendState": "Running",
 "Self": {"ID": "s", "HostName": "laptop", "DNSName": "laptop.tail1.ts.net.", "OS": "macOS", "Online": true},
 "Peer": {
  "a": {"ID": "a", "HostName": "web", "DNSName": "web.tail1.ts.net.", "OS": "linux", "Online": true},
  "b": {"ID": "b", "HostName": "localhost", "DNSName": "phone.tail1.ts.net.", "OS": "iOS"},
  "c": {"ID": "c", "HostName": "attic", "DNSName": "attic.tail1.ts.net.", "OS": "macOS"},
  "d": {"ID": "d", "HostName": "studio", "OS": "macOS", "Online": true},
  "e": null
 }}`

func TestParse(t *testing.T) {
	ms, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range ms {
		names = append(names, m.Name)
		if m.Self != (m.ID == "s") {
			t.Errorf("%s: self = %v", m.Name, m.Self)
		}
	}
	if got, want := strings.Join(names, " "), "laptop studio attic web phone"; got != want {
		t.Errorf("order = %q, want %q", got, want)
	}
	if ms[3].Kind != Linux || ms[4].Kind != Other || ms[4].Online {
		t.Errorf("web %+v, phone %+v", ms[3], ms[4])
	}
}

func TestParseNotRunning(t *testing.T) {
	for _, state := range []string{"NeedsLogin", "Stopped", "Starting"} {
		if _, err := Parse([]byte(`{"BackendState":"` + state + `"}`)); err == nil {
			t.Errorf("%s: no error", state)
		}
	}
	if _, err := Parse([]byte("nope")); err == nil {
		t.Error("bad JSON: no error")
	}
}
