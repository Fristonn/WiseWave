package discord

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHandshakeDeadlineWithOtherFrames(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	go func() {
		if _, _, err := readPacket(server); err != nil {
			return
		}
		for {
			if writeFrame(server, nil, frameOpcode, map[string]string{"evt": "OTHER"}) != nil {
				return
			}
			if writePacket(server, nil, pingOpcode, []byte("ping")) != nil {
				return
			}
			if opcode, _, err := readPacket(server); err != nil || opcode != pongOpcode {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, _, err := connect(ctx, "1", func(context.Context) (net.Conn, error) { return client, nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("handshake error = %v", err)
	}
}

func TestConcurrentPresenceUpdatesWhileDialing(t *testing.T) {
	dialing := make(chan struct{})
	session := newSession("1", func(ctx context.Context) (net.Conn, error) {
		close(dialing)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	t.Cleanup(session.Close)
	session.Update(State{Connect: true})
	awaitSignal(t, dialing)
	var writers sync.WaitGroup
	writers.Add(32)
	for range 32 {
		go func() {
			defer writers.Done()
			for range 50 {
				session.Update(State{Title: "concurrent"})
			}
		}()
	}
	delivered := make(chan struct{})
	go func() {
		writers.Wait()
		session.Update(State{Title: "last"})
		close(delivered)
	}()
	awaitSignal(t, delivered)
	session.stateMu.Lock()
	got := session.latestState.Title
	session.stateMu.Unlock()
	if got != "last" {
		t.Fatalf("latest state = %q", got)
	}
	assertPromptClose(t, session)
}

func TestPauseClearsActivityAndReconnects(t *testing.T) {
	peers := make(chan net.Conn, 2)
	session := newSessionWithRetryInterval("1", func(ctx context.Context) (net.Conn, error) {
		client, peer := net.Pipe()
		select {
		case peers <- peer:
			return client, nil
		case <-ctx.Done():
			client.Close()
			peer.Close()
			return nil, ctx.Err()
		}
	}, 10*time.Millisecond)
	t.Cleanup(session.Close)
	session.Update(State{Connect: true, Playing: true, VideoID: "first", Title: "song"})
	peer := acceptRPC(t, peers)
	if activity := acknowledgeActivity(t, peer); string(activity) == "null" {
		t.Fatal("playing did not publish activity")
	}
	session.Update(State{Connect: true, VideoID: "first"})
	if activity := acknowledgeActivity(t, peer); string(activity) != "null" {
		t.Fatalf("pause left activity published: %s", activity)
	}
	peer.Close()
	reconnected := acceptRPC(t, peers)
	session.Update(State{Connect: true, Playing: true, VideoID: "first"})
	if activity := acknowledgeActivity(t, reconnected); string(activity) == "null" {
		t.Fatal("resuming after reconnect did not publish activity")
	}
	assertPromptClose(t, session)
}

func TestCloseDuringPendingRPC(t *testing.T) {
	for _, stage := range []string{"handshake read", "activity write", "activity response"} {
		t.Run(stage, func(t *testing.T) {
			client, peer := net.Pipe()
			defer peer.Close()
			session := newSession("1", func(context.Context) (net.Conn, error) { return client, nil })
			t.Cleanup(session.Close)
			session.Update(State{Playing: true, VideoID: "song"})
			peer.SetDeadline(time.Now().Add(time.Second))
			if opcode, _, err := readPacket(peer); err != nil || opcode != handshakeCode {
				t.Fatalf("handshake packet opcode %d, error %v", opcode, err)
			}
			if stage != "handshake read" {
				sendReady(t, peer)
			}
			if stage == "activity response" {
				if opcode, _, err := readPacket(peer); err != nil || opcode != frameOpcode {
					t.Fatalf("activity packet opcode %d, error %v", opcode, err)
				}
			}
			assertPromptClose(t, session)
		})
	}
}

func TestArtworkURLKeepsSignedURLIntact(t *testing.T) {
	signed := "https://example.org/art?token=" + strings.Repeat("x", 200)
	if got := validArtworkURL(signed); got != signed {
		t.Fatalf("signed URL changed: %q", got)
	}
	if got := validArtworkURL(signed + strings.Repeat("x", 100)); got != "" {
		t.Fatal("oversized URL should be omitted")
	}
}

func awaitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for operation")
	}
}

func assertPromptClose(t *testing.T, session *Session) {
	t.Helper()
	closed := make(chan struct{})
	go func() {
		session.Close()
		close(closed)
	}()
	awaitSignal(t, closed)
}

func acceptRPC(t *testing.T, peers <-chan net.Conn) net.Conn {
	t.Helper()
	select {
	case peer := <-peers:
		t.Cleanup(func() { peer.Close() })
		peer.SetDeadline(time.Now().Add(time.Second))
		if opcode, _, err := readPacket(peer); err != nil || opcode != handshakeCode {
			t.Fatalf("handshake packet opcode %d, error %v", opcode, err)
		}
		sendReady(t, peer)
		return peer
	case <-time.After(time.Second):
		t.Fatal("session did not connect")
		return nil
	}
}

func sendReady(t *testing.T, peer net.Conn) {
	t.Helper()
	if err := writeFrame(peer, nil, frameOpcode, map[string]string{"evt": "READY"}); err != nil {
		t.Fatal(err)
	}
}

func acknowledgeActivity(t *testing.T, peer net.Conn) json.RawMessage {
	t.Helper()
	opcode, body, err := readPacket(peer)
	if err != nil || opcode != frameOpcode {
		t.Fatalf("activity packet opcode %d, error %v", opcode, err)
	}
	var request struct {
		Command string `json:"cmd"`
		Nonce   string `json:"nonce"`
		Args    struct {
			Activity json.RawMessage `json:"activity"`
		} `json:"args"`
	}
	if err := json.Unmarshal(body, &request); err != nil || request.Command != "SET_ACTIVITY" {
		t.Fatalf("invalid activity request: %s (%v)", body, err)
	}
	if err := writeFrame(peer, nil, frameOpcode, rpcMessage{Nonce: request.Nonce, Command: request.Command}); err != nil {
		t.Fatal(err)
	}
	return request.Args.Activity
}
