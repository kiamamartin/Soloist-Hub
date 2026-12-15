package api

import (
	"time"

	"soloist-hub/internal/bus"
	"soloist-hub/internal/state"
	"soloist-hub/internal/store"
	"soloist-hub/internal/webapi"
)

// The types below are the public JSON contract. They are separate from the
// internal types so a refactor can't change or leak fields.

type coverDTO struct {
	URL  string `json:"url"`
	Size string `json:"size"`
}

type creatorDTO struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

type trackDTO struct {
	URI        string       `json:"uri"`
	EntityType string       `json:"entity_type"`
	Name       string       `json:"name"`
	AlbumURI   string       `json:"album_uri,omitempty"`
	Album      string       `json:"album,omitempty"`
	Creators   []creatorDTO `json:"creators"`
	Covers     []coverDTO   `json:"covers"`
	DurationMS int64        `json:"duration_ms"`
	Explicit   bool         `json:"explicit"`
}

type positionDTO struct {
	PositionMS  int64   `json:"position_ms"`
	TimestampMS int64   `json:"timestamp_ms"`
	Speed       float64 `json:"speed"`
}

type playbackDTO struct {
	Status   string      `json:"status"`
	Item     *trackDTO   `json:"item"`
	Context  *trackDTO   `json:"context"`
	Position positionDTO `json:"position"`
	Volume   int         `json:"volume"`
	IsActive bool        `json:"is_active"`
	Shuffle  bool        `json:"shuffle"`
	Repeat   string      `json:"repeat"`
	Actions  []string    `json:"available_actions"`
}

type queueEntryDTO struct {
	Source string    `json:"source"`
	Item   *trackDTO `json:"item"`
}

type queueDTO struct {
	Previous []queueEntryDTO `json:"previous"`
	Upcoming []queueEntryDTO `json:"upcoming"`
}

type deviceDTO struct {
	Name     string `json:"name"`
	LoggedIn bool   `json:"logged_in"`
	IsActive bool   `json:"is_active"`
}

type snapshotDTO struct {
	Connected    bool         `json:"connected"`
	ServerTimeMS int64        `json:"server_time_ms"`
	Device       *deviceDTO   `json:"device"`
	Playback     *playbackDTO `json:"playback"`
	Queue        queueDTO     `json:"queue"`
}

type commandResult struct {
	Command     string `json:"command"`
	Confirmed   bool   `json:"confirmed"`
	ConfirmedBy string `json:"confirmed_by,omitempty"`
}

type sessionDTO struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	CSRFToken string   `json:"csrf_token,omitempty"`
}

type buildDTO struct {
	Version   string    `json:"version"`
	BuiltAt   time.Time `json:"built_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Level     string    `json:"level"`
}

type soloistDTO struct {
	Connected     bool      `json:"connected"`
	Connections   uint64    `json:"connections"`
	Frames        uint64    `json:"frames"`
	UnknownEvents uint64    `json:"unknown_events"`
	DecodeErrors  uint64    `json:"decode_errors"`
	Build         *buildDTO `json:"build"`
}

type statusDTO struct {
	Version      string          `json:"version"`
	StartedAt    time.Time       `json:"started_at"`
	ServerTimeMS int64           `json:"server_time_ms"`
	MaxVolume    int             `json:"max_volume"`
	Soloist      soloistDTO      `json:"soloist"`
	Search       searchStatusDTO `json:"search"`
}

// searchStatusDTO describes the hub's own Spotify login.
type searchStatusDTO struct {
	Configured  bool       `json:"configured"`
	Connected   bool       `json:"connected"`
	ReconnectBy *time.Time `json:"reconnect_by"`
}

type searchDTO struct {
	Best  *trackDTO   `json:"best"`
	Items []*trackDTO `json:"items"`
}

type intentDTO struct {
	Action  string         `json:"action"`
	Item    *trackDTO      `json:"item,omitempty"` // what was picked, or is playing
	Command *commandResult `json:"command,omitempty"`
	Results *searchDTO     `json:"results,omitempty"`
}

type playDTO struct {
	Track      *trackDTO `json:"track"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	ListenedMS int64     `json:"listened_ms"`
	Counted    bool      `json:"counted"`
	Completed  bool      `json:"completed"`
	Skipped    bool      `json:"skipped"`
	Seeks      int       `json:"seeks"`
	Source     string    `json:"source"`
	ContextURI string    `json:"context_uri"`
}

type historyDTO struct {
	Plays      []playDTO `json:"plays"`
	NextBefore int64     `json:"next_before,omitempty"`
}

type summaryDTO struct {
	Entries    int     `json:"entries"`
	Plays      int     `json:"plays"`
	Completed  int     `json:"completed"`
	Skipped    int     `json:"skipped"`
	SkipRate   float64 `json:"skip_rate"`
	ListenedMS int64   `json:"listened_ms"`
}

type topDTO struct {
	URI        string       `json:"uri"`
	Name       string       `json:"name"`
	Creators   []creatorDTO `json:"creators"`
	Covers     []coverDTO   `json:"covers"`
	Plays      int          `json:"plays"`
	ListenedMS int64        `json:"listened_ms"`
}

type dayDTO struct {
	Date       string `json:"date"`
	ListenedMS int64  `json:"listened_ms"`
}

type tokenDTO struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Scopes     string     `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	Secret     string     `json:"secret,omitempty"` // only when just created
}

type certDTO struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

type sessionInfoDTO struct {
	ID         int64     `json:"id"`
	TokenID    int64     `json:"token_id"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	UserAgent  string    `json:"user_agent"`
	IP         string    `json:"ip"`
	Current    bool      `json:"current"`
}

type auditDTO struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Actor     string    `json:"actor"`
	ActorKind string    `json:"actor_kind"`
	Action    string    `json:"action"`
	Target    string    `json:"target"`
	ArgsJSON  string    `json:"args"`
	Result    string    `json:"result"`
	IP        string    `json:"ip"`
}

func toCreators(in []bus.Creator) []creatorDTO {
	out := make([]creatorDTO, 0, len(in))
	for _, c := range in {
		out = append(out, creatorDTO(c))
	}
	return out
}

func toCovers(in []bus.Cover) []coverDTO {
	out := make([]coverDTO, 0, len(in))
	for _, c := range in {
		out = append(out, coverDTO(c))
	}
	return out
}

func toTrackDTO(t *bus.Track) *trackDTO {
	if t == nil {
		return nil
	}
	return &trackDTO{
		URI: t.URI, EntityType: t.EntityType, Name: t.Name, AlbumURI: t.AlbumURI, Album: t.AlbumName,
		Creators: toCreators(t.Creators), Covers: toCovers(t.Covers), DurationMS: t.DurationMS, Explicit: t.Explicit,
	}
}

func toPlaybackDTO(p *bus.Playback) *playbackDTO {
	if p == nil {
		return nil
	}
	return &playbackDTO{
		Status: p.Status, Item: toTrackDTO(p.Item), Context: toTrackDTO(p.Context), Position: positionDTO(p.Position),
		Volume: p.Volume, IsActive: p.IsActive, Shuffle: p.Options.Shuffle, Repeat: p.Options.Repeat,
		Actions: append([]string{}, p.Available...),
	}
}

func toQueueDTO(q bus.Queue, limit int) queueDTO {
	conv := func(in []bus.QueueEntry) []queueEntryDTO {
		in = in[:min(len(in), limit)]
		out := make([]queueEntryDTO, 0, len(in))
		for _, e := range in {
			out = append(out, queueEntryDTO{Source: e.Source, Item: toTrackDTO(e.Item)})
		}
		return out
	}
	return queueDTO{Previous: conv(q.Previous), Upcoming: conv(q.Upcoming)}
}

func toDeviceDTO(a *bus.AuthState) *deviceDTO {
	if a == nil {
		return nil
	}
	return &deviceDTO{Name: a.DeviceName, LoggedIn: a.LoggedIn, IsActive: a.IsActive}
}

func toSnapshotDTO(s state.Snapshot, now time.Time) snapshotDTO {
	return snapshotDTO{
		Connected: s.Connected, ServerTimeMS: now.UnixMilli(), Device: toDeviceDTO(s.Auth),
		Playback: toPlaybackDTO(s.Playback), Queue: toQueueDTO(s.Queue, broadcastQueue),
	}
}

func toPlayDTO(p store.Play) playDTO {
	return playDTO{
		Track: toTrackDTO(&p.Track), StartedAt: p.StartedAt, EndedAt: p.EndedAt, ListenedMS: p.ListenedMS,
		Counted: p.Counted, Completed: p.Completed, Skipped: p.Skipped, Seeks: p.Seeks,
		Source: p.Source, ContextURI: p.ContextURI,
	}
}

func toSearchDTO(r webapi.Results) *searchDTO {
	out := &searchDTO{Best: toTrackDTO(r.Best), Items: make([]*trackDTO, 0, len(r.Items))}
	for i := range r.Items {
		out.Items = append(out.Items, toTrackDTO(&r.Items[i]))
	}
	return out
}

func opt(v time.Time) *time.Time {
	if v.IsZero() {
		return nil
	}
	v = v.UTC()
	return &v
}

func toTokenDTO(t store.Token) tokenDTO {
	return tokenDTO{
		ID: t.ID, Name: t.Name, Scopes: t.Scopes, CreatedAt: t.CreatedAt.UTC(),
		LastUsedAt: opt(t.LastUsedAt), ExpiresAt: opt(t.ExpiresAt), RevokedAt: opt(t.RevokedAt),
	}
}
