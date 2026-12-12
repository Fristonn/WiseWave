## [Unreleased]

## [0.1.6] - 2026-12-12

### Added

* **Error logs in Settings.** Open dated reports under About to see what happened. Use the separate folder button to find the saved files. WiseWave clears reports older than 30 days and trims the oldest first when storage exceeds 100 MB.
* **Playing mode for Discord.** Show the song title and how much time is left. Listening mode also has a No Name preset that shows the song without a separate app name.
* **Sidebars on smaller windows.** Open Your Library and Now Playing from the top bar when window space is tight.

### Changed

* **More songs in For You.** Browse up to 36 recommendations arranged in three rows.
* **Cleaner search results.** Track rows keep their artist links and omit view counts, play counts, and album names. Load more uses a compact button.

### Fixed

* **YouTube playback recovers from rejected and stalled streams.** WiseWave can switch to YouTube’s segmented audio, another compatible format, or the same verified recording from JioSaavn or Gaana.
* **Manually queued songs play first.** The queue takes priority when a track ends or you skip ahead, including when you started from Recents.
* **Fixes for smaller windows and keyboard navigation.** The screens you see while signing in fit smaller windows, the Island fits narrow displays, and the mini player controls retain keyboard focus.

## [0.1.5] - 2026-12-10

### Added

* **Local error reports.** Settings > About opens readable JSON reports. WiseWave never sends them automatically.
* **Choose what uninstall keeps.** Windows uninstall keeps your library, downloads, and settings by default, with an option to remove WiseWave data.
* **Performance Mode.** Quiets background visuals and paused playback polling, and uses Windows Efficiency Mode when the app is hidden and playback is idle.
* **Remove a song from Recents.** Remove a single history entry with confirmation, without deleting it from your library.

### Changed

* **Safer standalone runtime.** HTTP downloads and library rescans require a configured bearer token. The runtime limits browser origins and closes stalled connections.

### Fixed

* **More reliable playback startup and streaming.** WiseWave retries interrupted chunks and can use an alternate YouTube audio format when decoding fails.
* **The timeline shows what has loaded.** Played and buffered audio remain visible during stalls in the main and fullscreen players.
* **Windows taskbar icon and playlist sort keys.** The app sets its own taskbar icon, and pressing Up in the open sort menu selects the last option.
* **Visible playback controls stay active when the tray menu opens.** Performance Mode now follows the native window visibility, not focus.
* **Lower idle WebView2 memory.** Performance Mode closes the unused auxiliary view after 30 seconds when WiseWave is minimized or hidden and playback is idle.
* **Search shows tracks, albums, artists, and playlists in separate sections.** Missing artist and duration details are filled when available by exact track ID.
* **Private listening keeps recommendations intact.** It pauses new Recents entries and hides Discord activity without changing the feed.
* **The mini-player opens faster.** Hover or keyboard focus prepares it, and briefly hidden windows can be reused.
* **Download and clipboard feedback is clearer.** Downloads show live progress and a completion snackbar; copying no longer offers broken YouTube links for other providers.
* **More reliable JioSaavn playback.** WiseWave validates stream responses, honors bitrate limits, and refreshes rejected audio links. Song titles and artist names display decoded punctuation and symbols.
* **Discord activity clears when playback pauses.** WiseWave can reconnect while paused and cancels pending Discord requests when it quits.
* **Downloads stay saved if the list fails to refresh.** Failed jobs clear their progress state so the queue can continue. Standalone downloads retain their provider IDs in the library and play back from disk.
* **Artwork colors recover from loading failures.** WiseWave cancels timed-out requests, briefly waits before retrying unavailable covers, and groups nearby colors across the hue boundary.
* **Recommendation refreshes fetch new results.** If a refresh fails, WiseWave reports it and can keep the previous suggestions visible.

## [0.1.4] - 2026-12-07

### Added

* **Customize Discord activity.** Choose WiseWave, YouTube Music, One More Song, or your own “Listening to” name in Settings.
* **Show album details on Discord.** The Album Details layout adds the album below the track title and artist when album information is available. Choose Minimal for the compact card.

### Changed

* **Clearer Island colors.** The Island picks a more visible accent from the cover art, so the spectrum bars are easier to see with dark artwork.

### Fixed

* **Discover, Daily Mix, and For You stay populated when covers fail.** Missing or unavailable artwork no longer hides playable songs or mixes. When the catalog is unavailable, For You and Daily Mix can still draw from your liked songs, playlists, and listening history.
* **Discover shows available recommendations sooner.** The first batch of related tracks can appear while WiseWave is still looking up the rest.
* **Lyrics follow lead and backing vocals.** Backing vocals can highlight on their own timing, and lyrics with usable word timing keep their word-by-word highlights.
* **Stop clears the player and queue.** Stop cancels any in-progress track load and clears the current song, queue, and saved resume position.

## [0.1.3] - 2026-12-06

### Added

* **Personalized listening.** For You, Discover, and autoplay learn from your existing library and listening habits. Your taste profile stays on your device.
* **More control over recommendations.** Use “Never recommend again” in a song’s menu to hide it from suggestions.

### Changed

* **Faster Daily Mixes.** WiseWave loads tracks ahead of time so mixes open faster.
* **Simpler settings.** Menus open smoothly, lyrics options are easier to understand, and open source licenses slide into view.
* **Built-in updates.** Check for updates in Settings to read what’s new, track the download, and restart when you’re ready.

### Fixed

* **Play the whole mix.** Daily Mix and Discover queue the songs you see so playback continues through the list.

## 0.1.2

* matched the youtube music search order and added previews for pasted track and playlist links
* improved playback recovery after buffering stalls and reduced memory use for cached audio
* added smooth sidebar transitions and improved spacing for hindi lyrics
* check for and install signed windows updates directly from github

## 0.1.1

* added new island with playback controls when minimized or closed to tray
* swipe to change songs, scroll for volume and disable the island in settings
* get more varied song suggestions in your playlists

## 0.1.0

* install this version manually if you already have wisewave
* cleaner windows setup that leaves wisewave open until you start installing
* check github directly for new windows installers
* drag either sidebar past its minimum width and hold to collapse it
* long song titles and artist names scroll sooner in the for you popup
* copy song links from the song menu
