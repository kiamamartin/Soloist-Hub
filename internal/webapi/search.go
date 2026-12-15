package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"soloist-hub/internal/bus"
)

// Types are the kinds of result Soloist can play, in the order results are
// returned.
var Types = []string{"track", "album", "artist", "playlist", "show", "episode"}

// MaxLimit is the most results per type Spotify returns.
const MaxLimit = 10

const (
	searchTimeout = 8 * time.Second // including a token refresh
	cacheTTL      = time.Minute
	maxCached     = 100
)

// Results is a search answer.
type Results struct {
	Best  *bus.Track // what the query most likely means, or nil
	Items []bus.Track
}

// Pick returns the best match, or else the first result, or nil.
func (r Results) Pick() *bus.Track {
	if r.Best != nil {
		return r.Best
	}
	if len(r.Items) > 0 {
		return &r.Items[0]
	}
	return nil
}

type cached struct {
	results Results
	expires time.Time
}

// Search looks for query among types. The caller validates both.
func (c *Client) Search(ctx context.Context, query string, types []string, limit int) (Results, error) {
	if c.cfg.ClientID == "" {
		return Results{}, ErrNotConfigured
	}
	path := "/v1/search?" + url.Values{
		"q": {query}, "type": {strings.Join(types, ",")}, "limit": {strconv.Itoa(limit)}, "best_match": {"true"},
	}.Encode()
	now := c.cfg.Clock.Now()
	c.mu.Lock()
	hit, ok := c.cache[path]
	c.mu.Unlock()
	if ok && now.Before(hit.expires) {
		return hit.results, nil
	}

	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	body, err := c.get(ctx, path)
	if err != nil {
		return Results{}, err
	}
	results, err := parseResults(body, types)
	if err != nil {
		return Results{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.login == nil { // disconnected meanwhile
		return results, nil
	}
	if len(c.cache) >= maxCached {
		clear(c.cache)
	}
	c.cache[path] = cached{results: results, expires: now.Add(cacheTTL)}
	return results, nil
}

// get fetches path, renewing the access token once if Spotify rejects it.
func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	stale := ""
	for range 2 {
		token, err := c.accessToken(ctx, stale)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.APIURL+path, nil)
		if err != nil {
			return nil, ErrUnavailable
		}
		req.Header.Set("Authorization", "Bearer "+token)
		status, body, err := c.do(req)
		switch {
		case err != nil:
			return nil, err
		case status == http.StatusOK:
			return body, nil
		case status != http.StatusUnauthorized:
			return nil, fmt.Errorf("%w: search answered %d", ErrUnavailable, status)
		}
		stale = token
	}
	return nil, fmt.Errorf("%w: search rejects new access tokens", ErrUnavailable)
}

type image struct {
	URL   string `json:"url"`
	Width int    `json:"width"`
}

type named struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

// item is the union of the result types' fields.
type item struct {
	named
	Type       string  `json:"type"`
	DurationMS int64   `json:"duration_ms"`
	Explicit   bool    `json:"explicit"`
	Images     []image `json:"images"`
	Artists    []named `json:"artists"`
	Publisher  string  `json:"publisher"`
	Album      *struct {
		named
		Images []image `json:"images"`
	} `json:"album"`
	Owner *struct {
		DisplayName string `json:"display_name"`
	} `json:"owner"`
}

func parseResults(body []byte, types []string) (Results, error) {
	var raw map[string]struct {
		Items []*item `json:"items"` // Spotify leaves null for unavailable playlists
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Results{}, errors.Join(ErrUnavailable, errors.New("webapi: unreadable search response"))
	}
	out := Results{Items: []bus.Track{}}
	for _, i := range raw["best_match"].Items {
		if i != nil && i.URI != "" && slices.Contains(types, i.Type) {
			best := i.track()
			out.Best = &best
			break
		}
	}
	for _, t := range Types {
		if !slices.Contains(types, t) {
			continue
		}
		for _, i := range raw[t+"s"].Items {
			if i != nil && i.URI != "" {
				out.Items = append(out.Items, i.track())
			}
		}
	}
	return out, nil
}

func (i *item) track() bus.Track {
	t := bus.Track{
		URI: i.URI, EntityType: i.Type, Name: i.Name, DurationMS: i.DurationMS, Explicit: i.Explicit,
		Creators: []bus.Creator{}, Covers: []bus.Cover{},
	}
	images := i.Images
	if i.Album != nil {
		t.AlbumURI, t.AlbumName = i.Album.URI, i.Album.Name
		images = i.Album.Images
	}
	for _, im := range images {
		t.Covers = append(t.Covers, bus.Cover{URL: im.URL, Size: im.size()})
	}
	for _, a := range i.Artists {
		t.Creators = append(t.Creators, bus.Creator(a))
	}
	if i.Owner != nil && i.Owner.DisplayName != "" {
		t.Creators = append(t.Creators, bus.Creator{Name: i.Owner.DisplayName})
	}
	if i.Publisher != "" {
		t.Creators = append(t.Creators, bus.Creator{Name: i.Publisher})
	}
	return t
}

// size uses Soloist's names for the same renditions.
func (im image) size() string {
	switch {
	case im.Width == 0:
		return "default"
	case im.Width < 200:
		return "small"
	case im.Width < 500:
		return "default"
	default:
		return "large"
	}
}
