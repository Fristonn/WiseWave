package integrations

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"wisewave-runtime/internal/discord"
	"wisewave-runtime/internal/innertube"
)

var youtubePresenceID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var spotifyPresenceID = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)
var gaanaPresenceSlug = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func presenceSongURL(id string) string {
	if youtubePresenceID.MatchString(id) {
		return "https://music.youtube.com/watch?v=" + id
	}
	if track, ok := strings.CutPrefix(id, "spotify:"); ok && spotifyPresenceID.MatchString(track) {
		return "https://open.spotify.com/track/" + track
	}
	if slug, ok := strings.CutPrefix(id, "gaana:"); ok && gaanaPresenceSlug.MatchString(slug) {
		return "https://gaana.com/song/" + slug
	}
	return ""
}

var multiArtistPattern = regexp.MustCompile(`(?i)(?:,|\s+&\s+|\s+(?:feat\.?|ft\.?|featuring)\s+)`)

func isSingleArtist(artist string) bool {
	trimmed := strings.TrimSpace(artist)
	if trimmed == "" {
		return false
	}
	return !multiArtistPattern.MatchString(trimmed)
}

const discordPresenceApplicationID = "1560537420376707092"

type DiscordState struct {
	TrackID      string  `json:"track_id"`
	Title        string  `json:"title"`
	Artist       string  `json:"artist"`
	ArtistID     string  `json:"artist_id"`
	ArtworkURL   string  `json:"artwork_url"`
	Position     float64 `json:"position"`
	Duration     float64 `json:"duration"`
	SeekVersion  uint64  `json:"seek_version"`
	Playing      bool    `json:"playing"`
	GameActivity bool    `json:"game_activity,omitempty"`
	Name         *string `json:"presence_name,omitempty"`
	Album        string  `json:"album,omitempty"`
	AlbumID      string  `json:"album_id,omitempty"`
	ButtonLabel  string  `json:"button_label,omitempty"`
	ButtonURL    string  `json:"button_url,omitempty"`
}

type DiscordProfile struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	GlobalName  string `json:"global_name"`
	Avatar      string `json:"avatar"`
	Bot         bool   `json:"bot"`
	PublicFlags int    `json:"public_flags"`
}

type Discord struct {
	mu      sync.Mutex
	session *discord.Session
	appID   string
	enabled bool
}

func NewDiscord() *Discord {
	return &Discord{
		appID: discordPresenceApplicationID,
	}
}

func (d *Discord) SetEnabled(enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.enabled = enabled
	if !enabled && d.session != nil {
		d.session.Close()
		d.session = nil
	}
}

func (d *Discord) IsEnabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.enabled
}

func (d *Discord) Profile() DiscordProfile {
	d.mu.Lock()
	if !d.enabled {
		d.mu.Unlock()
		return DiscordProfile{}
	}
	if d.session == nil {
		id, err := discord.ParseApplicationID(d.appID)
		if err != nil {
			d.mu.Unlock()
			return DiscordProfile{}
		}
		d.session = discord.New(id)
		d.session.Update(discord.State{Connect: true})
	}
	session := d.session
	d.mu.Unlock()
	identity := session.Identity()
	return DiscordProfile{ID: identity.ID, Username: identity.Username, GlobalName: identity.GlobalName, Avatar: identity.Avatar, Bot: identity.Bot, PublicFlags: identity.PublicFlags}
}

func (d *Discord) Update(state DiscordState) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.enabled {
		if d.session != nil {
			d.session.Close()
			d.session = nil
		}
		return
	}
	if !state.Playing || state.TrackID == "" {
		if d.session != nil {
			d.session.Update(discord.State{Connect: true})
		}
		return
	}
	if d.session == nil {
		id, err := discord.ParseApplicationID(d.appID)
		if err != nil {
			return
		}
		d.session = discord.New(id)
	}

	songURL := presenceSongURL(state.TrackID)
	youtube := youtubePresenceID.MatchString(state.TrackID)
	artistURL := ""
	if youtube && isSingleArtist(state.Artist) {
		if state.ArtistID != "" {
			if strings.HasPrefix(state.ArtistID, "UC") || strings.HasPrefix(state.ArtistID, "FE") {
				artistURL = fmt.Sprintf("https://music.youtube.com/channel/%s", state.ArtistID)
			} else {
				artistURL = fmt.Sprintf("https://music.youtube.com/browse/%s", state.ArtistID)
			}
		} else if state.Artist != "" {
			artistURL = fmt.Sprintf("https://music.youtube.com/search?q=%s", url.QueryEscape(state.Artist))
		}
	}

	albumURL := ""
	if youtube && state.Album != "" && innertube.ValidCatalogID(state.AlbumID, false) {
		albumURL = innertube.BrowseURL(state.AlbumID)
	}

	name := ""
	if state.Name != nil {
		name = *state.Name
	}
	d.session.Update(discord.State{
		Connect:      true,
		VideoID:      state.TrackID,
		Title:        state.Title,
		Artist:       state.Artist,
		SongURL:      songURL,
		ArtistURL:    artistURL,
		ArtworkURL:   state.ArtworkURL,
		Position:     time.Duration(state.Position * float64(time.Second)),
		Duration:     time.Duration(state.Duration * float64(time.Second)),
		SeekVersion:  state.SeekVersion,
		Playing:      state.Playing,
		GameActivity: state.GameActivity,
		Name:         name,
		SongNameOnly: state.Name != nil && name == "",
		Album:        state.Album,
		AlbumURL:     albumURL,
	})
}

func (d *Discord) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session != nil {
		d.session.Close()
		d.session = nil
	}
}
