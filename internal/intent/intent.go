// Package intent turns a line of text into a command, with a small fixed
// grammar. It decides nothing about permissions: the API checks the result
// like any other command. See docs/architecture.md §3.8.
package intent

import (
	"slices"
	"strconv"
	"strings"
)

// Actions.
const (
	Play    = "play"  // look up Query and play it
	Queue   = "queue" // look up Query and queue it
	Search  = "search"
	Resume  = "resume"
	Pause   = "pause"
	Next    = "next"
	Back    = "back"
	Volume  = "volume" // to Volume, or by Step if that isn't zero
	Shuffle = "shuffle"
	Repeat  = "repeat" // Value: off, track or context
	Now     = "now"    // what's playing?
)

// Intent is what a line of text asks for.
type Intent struct {
	Action string
	Query  string
	Type   string // what to look for: "album", "playlist", …; empty for anything
	Volume int
	Step   int
	On     bool
	Value  string
}

const volumeStep = 10

var simple = map[string]Intent{
	"play": {Action: Resume}, "resume": {Action: Resume},
	"pause": {Action: Pause}, "stop": {Action: Pause},
	"next": {Action: Next}, "skip": {Action: Next},
	"back": {Action: Back}, "previous": {Action: Back},
	"volume up": {Action: Volume, Step: volumeStep}, "volume down": {Action: Volume, Step: -volumeStep},
	"shuffle": {Action: Shuffle, On: true}, "shuffle on": {Action: Shuffle, On: true}, "shuffle off": {Action: Shuffle},
	"repeat": {Action: Repeat, Value: "context"}, "repeat context": {Action: Repeat, Value: "context"},
	"repeat track": {Action: Repeat, Value: "track"}, "repeat off": {Action: Repeat, Value: "off"},
	"what's playing": {Action: Now}, "whats playing": {Action: Now}, "what is playing": {Action: Now},
}

var types = []string{"track", "album", "artist", "playlist", "show", "episode"}

// Parse reads text. Anything that isn't a command is a search, so "next to
// me" finds a song instead of skipping one. Only empty text returns false.
func Parse(text string) (Intent, bool) {
	words := strings.Fields(strings.ReplaceAll(text, "’", "'"))
	if len(words) == 0 {
		return Intent{}, false
	}
	line := strings.ToLower(strings.Join(words, " "))
	if in, ok := simple[strings.TrimRight(line, "?!.")]; ok {
		return in, true
	}
	if n, ok := strings.CutPrefix(line, "volume "); ok {
		if v, err := strconv.Atoi(strings.TrimSuffix(n, "%")); err == nil {
			return Intent{Action: Volume, Volume: v}, true
		}
	}
	first := strings.ToLower(words[0])
	if len(words) == 1 || (first != Play && first != Queue) {
		return Intent{Action: Search, Query: strings.Join(words, " ")}, true
	}
	in := Intent{Action: first}
	words = words[1:]
	if first == Queue {
		in.Type = "track" // all Soloist can queue
		if strings.EqualFold(words[0], "track") && len(words) > 1 {
			words = words[1:]
		}
	} else if t := strings.ToLower(words[0]); len(words) > 1 && slices.Contains(types, t) {
		in.Type, words = t, words[1:]
	}
	in.Query = strings.Join(words, " ")
	return in, true
}
