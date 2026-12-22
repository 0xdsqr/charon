package tailnet

import (
	"strings"
	"testing"
)

const sample = `{
 "BackendState": "Running", "MagicDNSSuffix": "tail1.ts.net",
 "Self": {"ID": "s", "HostName": "laptop", "DNSName": "laptop.tail1.ts.net.", "OS": "macOS", "Online": true, "TailscaleIPs": ["100.64.0.1"]},
 "Peer": {
  "a": {"ID": "a", "HostName": "web", "DNSName": "web.tail1.ts.net.", "OS": "linux", "Online": true, "TailscaleIPs": ["fd7a::1", "100.64.0.2"]},
  "b": {"ID": "b", "HostName": "localhost", "DNSName": "phone.tail1.ts.net.", "OS": "iOS"},
  "c": {"ID": "c", "HostName": "attic", "DNSName": "attic.tail1.ts.net.", "OS": "macOS"},
  "d": {"ID": "d", "HostName": "studio", "DNSName": "studio.other.ts.net.", "OS": "macOS", "Online": true},
  "e": null
 }}`

func TestParse(t *testing.T) {
	ms, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	by := map[string]Machine{}
	for _, m := range ms {
		names = append(names, m.Name)
		by[m.Name] = m
	}
	if got, want := strings.Join(names, " "), "laptop studio attic web phone"; got != want {
		t.Errorf("order = %q, want %q", got, want)
	}
	if !by["laptop"].Self || by["studio"].Self {
		t.Error("the wrong machine is this one")
	}
	if w := by["web"]; w.Addr.String() != "100.64.0.2" || w.Kind != Linux {
		t.Errorf("web = %+v", w)
	}
	if m := by["studio"]; m.Host != "studio.other.ts.net" {
		t.Errorf("a shared machine needs its full name: %+v", m)
	}
	if m := by["attic"]; m.Host != "attic" {
		t.Errorf("attic = %+v", m)
	}
	if p := by["phone"]; p.Kind != Other || p.Addr.IsValid() {
		t.Errorf("phone = %+v", p)
	}
}

func TestFind(t *testing.T) {
	ms, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"web": "web", "WEB.tail1.ts.net": "web", "web.tail1.ts.net.": "web", "100.64.0.2": "web",
		"studio.other.ts.net": "studio", "studio": "", "nas.lan": "", "": "",
	} {
		got := ""
		if m := Find(ms, host); m != nil {
			got = m.Name
		}
		if got != want {
			t.Errorf("Find(%q) = %q, want %q", host, got, want)
		}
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

func TestParseWhoIs(t *testing.T) {
	p, err := parseWhoIs([]byte(`{"Node":{"Name":"web.tail1.ts.net.","User":7},"UserProfile":{"LoginName":"me@example.com"}}`))
	if want := (Peer{User: 7, Login: "me@example.com", Machine: "web.tail1.ts.net"}); err != nil || p != want {
		t.Errorf("%+v, %v", p, err)
	}
	p, err = parseWhoIs([]byte(`{"Node":{"Name":"ci.","User":7,"Tags":["tag:ci"]},"UserProfile":{"LoginName":"me@example.com"}}`))
	if err != nil || p.User != 0 || p.Login != "" {
		t.Errorf("a tagged machine is %+v, %v", p, err)
	}
}
