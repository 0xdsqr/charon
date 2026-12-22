package gui

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// Charon's world: rivers, boats, and what is met on the way across.
var (
	nameFirst = strings.Fields(`amber ashen bold brave bright calm clear cosy
		deep distant dusky early easy faint fair gentle golden hidden hushed
		keen kind late lively lunar mellow misty mossy nimble pale patient
		proud quick quiet silver sleepy slow soft steady still sunlit swift
		tidal tiny velvet violet wandering warm wild winding woven`)
	nameLast = strings.Fields(`anchor bank barge bay beacon bell brook canoe
		coin cove crane creek current delta dock drift ember eddy ferry fjord
		fog ford grove harbour heron inlet island jetty kelp lagoon lantern
		marsh moon moth oar otter owl pebble pier raft reed ripple river
		rudder sail shore skiff stone tide willow`)
)

// newName makes up a name for a session that no other has.
func (a *App) newName() string {
	taken := func(name string) bool {
		return slices.ContainsFunc(a.sessions, func(s *session) bool { return s.name == name })
	}
	var name string
	for range 100 {
		name = nameFirst[rand.IntN(len(nameFirst))] + "-" + nameLast[rand.IntN(len(nameLast))]
		if !taken(name) {
			return name
		}
	}
	return name + "-" + strconv.FormatUint(a.sessionCount, 10)
}
