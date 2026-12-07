package handlers

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"wisewave-runtime/internal/err"
	"wisewave-runtime/internal/external/spotify"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/models"
	"wisewave-runtime/internal/storage"
)

type TrackHandler struct {
	catalog *storage.Catalog
	tube    *innertube.Client
	spotify *spotify.Client
}

func (h *TrackHandler) Radio(c *fiber.Ctx) error {
	id := strings.TrimSpace(c.Query("id"))
	if id == "" {
		return err.Respond(c, fmt.Errorf("track required"), fiber.StatusBadRequest)
	}
	tracks, failure := h.tube.Related(id)
	if failure != nil {
		return err.Respond(c, failure, fiber.StatusBadGateway)
	}
	return c.JSON(fiber.Map{"data": tracks, "source": "wisewave"})
}

func NewTrackHandler(
	catalog *storage.Catalog,
	tube *innertube.Client,
	spotify *spotify.Client,
) *TrackHandler {
	return &TrackHandler{
		catalog: catalog,
		tube:    tube,
		spotify: spotify,
	}
}

func (h *TrackHandler) GetTracks(c *fiber.Ctx) error {
	tracks := h.catalog.GetAllTracks()
	return c.JSON(fiber.Map{
		"data":  tracks,
		"total": len(tracks),
	})
}

func (h *TrackHandler) GetTrack(c *fiber.Ctx) error {
	id := requestTrackID(c)
	track, exists := h.catalog.GetTrack(id)
	if !exists {
		return err.Respond(c, fmt.Errorf("track not found in local library"), fiber.StatusNotFound)
	}
	return c.JSON(fiber.Map{
		"data": track,
	})
}

func (h *TrackHandler) Search(c *fiber.Ctx) error {
	query := strings.TrimSpace(c.Query("q"))
	if len(query) > 512 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid search query"})
	}
	if query == "" {
		return c.JSON(fiber.Map{"data": []models.Track{}, "total": 0})
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 20*time.Second)
	defer cancel()
	tracks, failure := h.tube.MusicClient.SearchTracks(ctx, query)
	if failure != nil {
		return err.Respond(c, failure, fiber.StatusBadGateway)
	}
	return c.JSON(fiber.Map{"data": tracks, "total": len(tracks), "query": query, "source": "wisewave"})
}

func (h *TrackHandler) GetAlbums(c *fiber.Ctx) error {
	albums := h.catalog.GetAllAlbums()
	return c.JSON(fiber.Map{
		"data":  albums,
		"total": len(albums),
	})
}

func (h *TrackHandler) GetSpotifyPlaylist(c *fiber.Ctx) error {
	target := c.Params("id")
	if target == "" {
		target = c.Query("url")
	}
	if target == "" {
		target = c.Query("id")
	}
	if target == "" {
		return err.Respond(c, fmt.Errorf("playlist identifier or url is required"), fiber.StatusBadRequest)
	}

	offset := 0
	if offsetStr := c.Query("offset"); offsetStr != "" {
		if parsed, failure := strconv.Atoi(offsetStr); failure == nil && parsed >= 0 {
			offset = parsed
		}
	} else if cont := c.Query("continuation"); strings.HasPrefix(cont, "sp-playlist:") {
		parts := strings.Split(cont, ":")
		if len(parts) == 3 {
			if parsed, failure := strconv.Atoi(parts[2]); failure == nil && parsed >= 0 {
				offset = parsed
			}
		}
	}

	detail, failure := h.spotify.GetPlaylist(target, offset)
	if failure != nil {
		return err.Respond(c, failure, fiber.StatusNotFound)
	}

	return c.JSON(fiber.Map{
		"data": detail,
	})
}

func (h *TrackHandler) GetSpotifyTrack(c *fiber.Ctx) error {
	id := c.Params("id")
	if len(id) != 22 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" {
		return err.Respond(c, fmt.Errorf("invalid track"), fiber.StatusBadRequest)
	}
	track, failure := h.spotify.GetTrack(id)
	if failure != nil {
		return err.Respond(c, failure, fiber.StatusNotFound)
	}
	return c.JSON(fiber.Map{"data": track, "source": "wisewave"})
}
