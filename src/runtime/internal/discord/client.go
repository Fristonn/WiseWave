package discord

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	rpcVersion    = 1
	frameOpcode   = uint32(1)
	handshakeCode = uint32(0)
	closeOpcode   = uint32(2)
	pingOpcode    = uint32(3)
	pongOpcode    = uint32(4)
	maxFrameSize  = 1 << 20
	rpcTimeout    = 3 * time.Second
	retryInterval = 3 * time.Second
	retryCheck    = time.Second
)

var nextNonce atomic.Uint64

type ApplicationID string

func ParseApplicationID(raw string) (ApplicationID, error) {
	if raw == "" {
		return "", errors.New("discord application ID is empty")
	}
	for _, digit := range raw {
		if digit < '0' || digit > '9' {
			return "", errors.New("discord application ID must contain only digits")
		}
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		return "", errors.New("discord application ID must be a non-zero decimal number")
	}
	return ApplicationID(raw), nil
}

type State struct {
	Connect      bool
	VideoID      string
	Title        string
	Artist       string
	SongURL      string
	ArtistURL    string
	ArtworkURL   string
	Position     time.Duration
	Duration     time.Duration
	SeekVersion  uint64
	Playing      bool
	GameActivity bool
	SongNameOnly bool
	Name         string
	Album        string
	AlbumURL     string
}

type Identity struct {
	ID          string
	Username    string
	GlobalName  string
	Avatar      string
	Bot         bool
	PublicFlags int
}

type Session struct {
	updates       chan struct{}
	stateMu       sync.Mutex
	latestState   State
	ctx           context.Context
	cancel        context.CancelFunc
	done          chan struct{}
	retryInterval time.Duration
	identityMu    sync.RWMutex
	identity      Identity
}

func (s *Session) Identity() Identity {
	s.identityMu.RLock()
	defer s.identityMu.RUnlock()
	return s.identity
}

func (s *Session) setIdentity(identity Identity) {
	s.identityMu.Lock()
	s.identity = identity
	s.identityMu.Unlock()
}

type dialFunc func(context.Context) (net.Conn, error)

func New(id ApplicationID) *Session {
	return newSession(id, dialDiscord)
}

func newSession(id ApplicationID, dial dialFunc) *Session {
	return newSessionWithRetryInterval(id, dial, retryInterval)
}

func newSessionWithRetryInterval(id ApplicationID, dial dialFunc, interval time.Duration) *Session {
	if interval <= 0 {
		interval = retryInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{
		updates: make(chan struct{}, 1), ctx: ctx, cancel: cancel, done: make(chan struct{}),
		retryInterval: interval,
	}
	go s.run(id, dial)
	return s
}

func (s *Session) Update(state State) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.ctx.Err() != nil {
		return
	}
	s.latestState = state
	select {
	case s.updates <- struct{}{}:
	default:
	}
}

func (s *Session) Close() {
	s.cancel()
	<-s.done
}

func (state State) hasActivity() bool {
	return state.Playing && state.VideoID != ""
}

func (state State) needsConnection() bool {
	return state.Connect || state.hasActivity()
}

func (s *Session) run(id ApplicationID, dial dialFunc) {
	defer close(s.done)
	var conn net.Conn
	var reader *rpcReader
	var incoming <-chan rpcReadResult
	var latest State
	var lastSent activityKey
	var sent bool
	var lastStartedAt int64
	retryAt := time.Time{}
	ticker := time.NewTicker(min(retryCheck, s.retryInterval))
	defer ticker.Stop()

	closeConnection := func(clear bool) {
		if conn == nil {
			return
		}
		if clear && sent && reader != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			_ = setActivity(ctx, conn, reader, nil)
			cancel()
		}
		if reader != nil {
			close(reader.stop)
		}
		_ = conn.Close()
		if reader != nil {
			<-reader.done
		}
		conn, reader, incoming = nil, nil, nil
		sent = false
		s.setIdentity(Identity{})
	}

	update := func(state State) {
		latest = state
		if s.ctx.Err() != nil {
			return
		}
		if state.needsConnection() && conn == nil && !time.Now().Before(retryAt) {
			connected, identity, err := connect(s.ctx, id, dial)
			if err != nil {
				retryAt = time.Now().Add(s.retryInterval)
				return
			}
			conn = connected
			s.setIdentity(identity)
			reader = startRPCReader(conn)
			incoming = reader.events
			sent = false
		}
		if conn == nil {
			return
		}
		if !state.hasActivity() {
			if sent {
				if err := setActivity(s.ctx, conn, reader, nil); err != nil {
					log.Printf("clear Discord Rich Presence: %v", err)
					closeConnection(false)
					retryAt = time.Now().Add(s.retryInterval)
				}
				sent = false
			}
			return
		}

		key := keyFor(state)
		if sent && key == lastSent {
			return
		}
		position := state.Position
		if position < 0 {
			position = 0
		}
		startedAt := time.Now().Add(-position).Unix()
		if sent && key.VideoID == lastSent.VideoID && key.SeekVersion == lastSent.SeekVersion {
			startedAt = lastStartedAt
		}
		activity := makeActivity(state, startedAt)
		if err := setActivity(s.ctx, conn, reader, activity); err != nil {
			log.Printf("update Discord Rich Presence: %v", err)
			closeConnection(false)
			retryAt = time.Now().Add(s.retryInterval)
			return
		}
		lastStartedAt = startedAt
		lastSent, sent = key, true
	}

	for {
		select {
		case <-s.updates:
			s.stateMu.Lock()
			state := s.latestState
			s.stateMu.Unlock()
			update(state)
		case <-ticker.C:
			if latest.needsConnection() && conn == nil {
				update(latest)
			}
		case result, ok := <-incoming:
			if !ok || result.err != nil {
				if result.err != nil {
					log.Printf("Discord Rich Presence disconnected: %v", result.err)
				}
				closeConnection(false)
				retryAt = time.Now().Add(s.retryInterval)
			}
		case <-s.ctx.Done():
			closeConnection(true)
			return
		}
	}
}

type activityKey struct {
	VideoID      string
	Title        string
	Artist       string
	SongURL      string
	ArtistURL    string
	ArtworkURL   string
	Duration     time.Duration
	SeekVersion  uint64
	GameActivity bool
	SongNameOnly bool
	Name         string
	Album        string
	AlbumURL     string
}

func keyFor(state State) activityKey {
	return activityKey{
		VideoID: state.VideoID, Title: state.Title, Artist: state.Artist,
		SongURL: state.SongURL, ArtistURL: state.ArtistURL,
		ArtworkURL: state.ArtworkURL, Duration: state.Duration.Truncate(time.Second), SeekVersion: state.SeekVersion,
		GameActivity: state.GameActivity, SongNameOnly: state.SongNameOnly, Name: state.Name, Album: state.Album, AlbumURL: state.AlbumURL,
	}
}

type activity struct {
	Name              string      `json:"name,omitempty"`
	Type              int         `json:"type"`
	StatusDisplayType int         `json:"status_display_type,omitempty"`
	Details           string      `json:"details,omitempty"`
	DetailsURL        string      `json:"details_url,omitempty"`
	State             string      `json:"state,omitempty"`
	StateURL          string      `json:"state_url,omitempty"`
	Timestamps        *timestamps `json:"timestamps,omitempty"`
	Assets            *assets     `json:"assets,omitempty"`
}

type timestamps struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

type assets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
	LargeURL   string `json:"large_url,omitempty"`
}

func makeActivity(state State, startedAt int64) *activity {
	a := &activity{
		State:    truncate(state.Artist, 128),
		StateURL: state.ArtistURL,
	}
	songNameOnly := state.GameActivity || state.SongNameOnly
	if !state.GameActivity {
		a.Type = 2
	}
	if songNameOnly {
		a.Name = truncate(strings.TrimSpace(state.Title), 128)
	} else {
		a.StatusDisplayType = 1
		a.Details = truncate(state.Title, 128)
		a.DetailsURL = state.SongURL
		if name := strings.TrimSpace(state.Name); name != "" && name != "WiseWave" {
			a.Name = truncate(name, 128)
			a.StatusDisplayType = 0
		}
	}
	album := strings.TrimSpace(state.Album)
	if strings.EqualFold(album, strings.TrimSpace(state.Title)) {
		album = ""
	}
	a.Timestamps = activityTimestamps(state, startedAt)
	if artworkURL := validArtworkURL(state.ArtworkURL); artworkURL != "" {
		a.Assets = &assets{
			LargeImage: artworkURL,
			LargeText:  truncate(album, 128),
		}
		if album != "" {
			a.Assets.LargeURL = state.AlbumURL
		}
		if songNameOnly && a.Assets.LargeURL == "" {
			a.Assets.LargeURL = state.SongURL
		}
	}
	return a
}

func activityTimestamps(state State, startedAt int64) *timestamps {
	if state.Position < 0 {
		return nil
	}
	if state.GameActivity {
		if state.Duration <= 0 || state.Position >= state.Duration {
			return nil
		}
		seconds := int64((state.Duration-1)/time.Second) + 1
		return &timestamps{End: startedAt + seconds}
	}
	result := &timestamps{Start: startedAt}
	if state.Duration > 0 {
		result.End = startedAt + int64(state.Duration/time.Second)
	}
	return result
}

func validArtworkURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if raw == "wisewave_logo" {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || utf8.RuneCountInString(raw) > 256 {
		return ""
	}
	return raw
}

func truncate(text string, limit int) string {
	if len([]rune(text)) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func connect(parent context.Context, id ApplicationID, dial dialFunc) (net.Conn, Identity, error) {
	ctx, cancel := context.WithTimeout(parent, rpcTimeout)
	defer cancel()
	conn, err := dial(ctx)
	if err != nil {
		return nil, Identity{}, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	identity, err := handshake(ctx, conn, id)
	stopped := stop()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil || !stopped {
		_ = conn.Close()
		return nil, Identity{}, err
	}
	return conn, identity, nil
}

func handshake(ctx context.Context, conn net.Conn, id ApplicationID) (Identity, error) {
	if err := writeFrame(conn, nil, handshakeCode, map[string]any{"v": rpcVersion, "client_id": string(id)}); err != nil {
		return Identity{}, err
	}
	for ctx.Err() == nil {
		opcode, body, err := readPacket(conn)
		if err != nil {
			return Identity{}, err
		}
		if opcode == pingOpcode {
			if err := writePacket(conn, nil, pongOpcode, body); err != nil {
				return Identity{}, err
			}
			continue
		}
		if opcode != frameOpcode {
			return Identity{}, fmt.Errorf("unexpected Discord handshake response opcode %d", opcode)
		}
		var message rpcMessage
		if err := json.Unmarshal(body, &message); err != nil {
			return Identity{}, err
		}
		if message.Event == "ERROR" {
			return Identity{}, fmt.Errorf("discord RPC handshake error: %s", message.Data)
		}
		if message.Event == "READY" {
			return identityFromReady(message.Data), nil
		}
	}
	return Identity{}, ctx.Err()
}

func identityFromReady(data json.RawMessage) Identity {
	var ready struct {
		User struct {
			ID          string `json:"id"`
			Username    string `json:"username"`
			GlobalName  string `json:"global_name"`
			Avatar      string `json:"avatar"`
			Bot         bool   `json:"bot"`
			PublicFlags int    `json:"public_flags"`
		} `json:"user"`
	}
	if json.Unmarshal(data, &ready) != nil {
		return Identity{}
	}
	return Identity{ID: ready.User.ID, Username: ready.User.Username, GlobalName: ready.User.GlobalName, Avatar: ready.User.Avatar, Bot: ready.User.Bot, PublicFlags: ready.User.PublicFlags}
}

type rpcMessage struct {
	Command string          `json:"cmd"`
	Event   string          `json:"evt"`
	Nonce   string          `json:"nonce"`
	Data    json.RawMessage `json:"data"`
}

type rpcReadResult struct {
	message rpcMessage
	err     error
}

type rpcReader struct {
	events  chan rpcReadResult
	stop    chan struct{}
	done    chan struct{}
	writeMu sync.Mutex
}

func startRPCReader(conn net.Conn) *rpcReader {
	reader := &rpcReader{
		events: make(chan rpcReadResult, 16),
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	go func() {
		defer close(reader.done)
		defer close(reader.events)
		emit := func(result rpcReadResult) bool {
			select {
			case reader.events <- result:
				return true
			case <-reader.stop:
				return false
			}
		}
		for {
			opcode, body, err := readPacket(conn)
			if err != nil {
				emit(rpcReadResult{err: err})
				return
			}
			switch opcode {
			case pingOpcode:
				if err := writePacket(conn, &reader.writeMu, pongOpcode, body); err != nil {
					emit(rpcReadResult{err: err})
					return
				}
			case pongOpcode:
				continue
			case closeOpcode:
				emit(rpcReadResult{err: errors.New("discord RPC server closed the connection")})
				return
			case frameOpcode:
				var message rpcMessage
				if err := json.Unmarshal(body, &message); err != nil {
					emit(rpcReadResult{err: err})
					return
				}
				if !emit(rpcReadResult{message: message}) {
					return
				}
			default:
				emit(rpcReadResult{err: fmt.Errorf("unexpected Discord RPC opcode %d", opcode)})
				return
			}
		}
	}()
	return reader
}

func setActivity(parent context.Context, conn net.Conn, reader *rpcReader, current *activity) error {
	ctx, cancel := context.WithTimeout(parent, rpcTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	nonce := strconv.Itoa(os.Getpid()) + "-" + strconv.FormatUint(nextNonce.Add(1), 10)
	request := map[string]any{
		"cmd":   "SET_ACTIVITY",
		"args":  map[string]any{"pid": os.Getpid(), "activity": current},
		"nonce": nonce,
	}
	if err := writeFrame(conn, &reader.writeMu, frameOpcode, request); err != nil {
		return err
	}
	for ctx.Err() == nil {
		var message rpcMessage
		select {
		case result, ok := <-reader.events:
			if !ok {
				return io.EOF
			}
			if result.err != nil {
				return result.err
			}
			message = result.message
		case <-ctx.Done():
			return ctx.Err()
		}
		if message.Nonce != nonce {
			continue
		}
		if message.Command == "ERROR" || message.Event == "ERROR" {
			return fmt.Errorf("discord RPC error: %s", message.Data)
		}
		return ctx.Err()
	}
	return ctx.Err()
}

func writeFrame(conn net.Conn, writeMu *sync.Mutex, opcode uint32, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > maxFrameSize {
		return fmt.Errorf("discord RPC frame exceeds %d bytes", maxFrameSize)
	}
	return writePacket(conn, writeMu, opcode, body)
}

func writePacket(conn net.Conn, writeMu *sync.Mutex, opcode uint32, body []byte) error {
	if writeMu != nil {
		writeMu.Lock()
		defer writeMu.Unlock()
	}
	if err := conn.SetWriteDeadline(time.Now().Add(rpcTimeout)); err != nil {
		return err
	}
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	var header [8]byte
	binary.LittleEndian.PutUint32(header[:4], opcode)
	binary.LittleEndian.PutUint32(header[4:], uint32(len(body)))
	if err := writeAll(conn, header[:]); err != nil {
		return err
	}
	return writeAll(conn, body)
}

func readPacket(conn net.Conn) (uint32, []byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return 0, nil, err
	}
	opcode, size := binary.LittleEndian.Uint32(header[:4]), binary.LittleEndian.Uint32(header[4:])
	if size > maxFrameSize {
		return 0, nil, fmt.Errorf("discord RPC frame exceeds %d bytes", maxFrameSize)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(conn, body); err != nil {
		return 0, nil, err
	}
	return opcode, body, nil
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := writer.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
