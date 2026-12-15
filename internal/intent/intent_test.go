package intent

import "testing"

func TestParse(t *testing.T) {
	for text, want := range map[string]Intent{
		"play":                        {Action: Resume},
		" Resume ":                    {Action: Resume},
		"pause":                       {Action: Pause},
		"NEXT":                        {Action: Next},
		"back":                        {Action: Back},
		"volume 30":                   {Action: Volume, Volume: 30},
		"volume 30%":                  {Action: Volume, Volume: 30},
		"volume 300":                  {Action: Volume, Volume: 300}, // the API refuses it
		"volume -5":                   {Action: Volume, Volume: -5},
		"volume up":                   {Action: Volume, Step: 10},
		"volume  down":                {Action: Volume, Step: -10},
		"shuffle on":                  {Action: Shuffle, On: true},
		"shuffle off":                 {Action: Shuffle},
		"repeat track":                {Action: Repeat, Value: "track"},
		"repeat off":                  {Action: Repeat, Value: "off"},
		"What’s playing?":             {Action: Now},
		"play lofi beats":             {Action: Play, Query: "lofi beats"},
		"Play  Lofi   Beats":          {Action: Play, Query: "Lofi Beats"},
		"play album Kid A":            {Action: Play, Type: "album", Query: "Kid A"},
		"play playlist morning run":   {Action: Play, Type: "playlist", Query: "morning run"},
		"play album":                  {Action: Play, Query: "album"}, // nothing to restrict
		"queue karma police":          {Action: Queue, Type: "track", Query: "karma police"},
		"queue track karma police":    {Action: Queue, Type: "track", Query: "karma police"},
		"queue":                       {Action: Search, Query: "queue"},
		"next to me":                  {Action: Search, Query: "next to me"},
		"volume loud":                 {Action: Search, Query: "volume loud"},
		"karma police":                {Action: Search, Query: "karma police"},
		`play {"command":"activate"}`: {Action: Play, Query: `{"command":"activate"}`},
	} {
		if got, ok := Parse(text); !ok || got != want {
			t.Errorf("%q = %+v, want %+v", text, got, want)
		}
	}
	if _, ok := Parse(" \t"); ok {
		t.Error("empty text accepted")
	}
}
