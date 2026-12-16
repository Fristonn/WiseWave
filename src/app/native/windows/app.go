package windows

import (
	"context"
	"errors"
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	spotifyaccount "wisewave-runtime/desktop/accounts/Spotify"
	"wisewave-runtime/desktop/efficiency"
	"wisewave-runtime/desktop/integrations"
	"wisewave-runtime/desktop/player"
	"wisewave-runtime/desktop/reports"
	"wisewave/src/app/native/accounts/Spotify"
	"wisewave/src/app/native/accounts/YouTube"
	"wisewave/src/app/native/identity"
	"wisewave/src/app/native/system"
	"wisewave/src/app/native/tokens"
)

func Run(icon []byte) {
	identity.Init()
	mygo.App.SetName("WiseWave")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.Use(updater.New(updater.Options{
		Icon:     icon,
		Language: "en",
		Strings: map[string]updater.Strings{"en": {
			Title: "updates", MenuItem: "check for updates", Checking: "checking for updates…",
			Cancel: "cancel", OK: "ok", UpToDate: "you're up to date",
			UpToDateMessage: "%s %s is already the latest version",
			Unavailable:     "can't update here", UnavailableMessage: "%s can't update from the folder it's installed in",
			DevelopmentBuild: "you can check for updates in the installed app",
			Error:            "something went wrong with the update", CheckError: "couldn't check for updates", InstallError: "couldn't install the update",
			Available: "there's a new version of %s", AvailableMessage: "%s %s is out, and you're on %s",
			ReleaseNotes: "what's new", AutomaticDownloads: "download updates automatically",
			Skip: "skip this version", RemindLater: "remind me later", Install: "install update",
			Downloading: "downloading the update…", Installing: "installing the update…",
			Ready: "ready to restart", ReadyMessage: "%s %s is ready to go", Later: "later", Relaunch: "restart now",
		}},
	}))
	var engine *tokens.Engine
	music := player.NewMusicWithTokens(func(ctx context.Context, videoID, visitor string) (string, string, error) {
		if engine == nil {
			return "", "", errors.New("token engine unavailable")
		}
		return engine.Tokens(ctx, videoID, visitor)
	})
	mini := &MiniWindow{}
	island := &IslandWindow{}
	trayControl := &TrayControl{mini: mini, island: island}
	trayControl.islandDisabled.Store(islandDisabledPreference())
	caption := &CaptionControls{}
	mygo.App.OnWindowCreated(observeWindowEfficiency)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		efficiency.SetIdleCleanup(nil)
		efficiency.SetEnabled(false)
		trayControl.quitting.Store(true)
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if trayControl.window != nil {
			if err := trayControl.Action("open"); err != nil {
				log.Printf("show existing window: %v", err)
			}
		}
	})
	recorder := reports.New(mygo.App.Version(), mygo.IsDev())
	playback := player.NewPlayback(music, recorder)
	trayControl.minimizeToTray.Store(true)
	discord := integrations.NewDiscord()
	mygo.App.OnQuit(discord.Close)
	cacheCtx, stopCacheMaintenance := context.WithCancel(context.Background())
	defer stopCacheMaintenance()
	go player.MaintainTransientCaches(cacheCtx, music)
	mediaSession := integrations.NewMediaSession(playback)
	spotifyAccount := spotifyaccount.NewSpotifyAccount()
	spotifyaccount.WireSpotifySearch(spotifyAccount, player.SpotifyTrackSearcher(music))
	spotifyLogin := spotify.NewSpotifyLogin(spotifyAccount)
	youtubeAccount := player.NewYouTubeAccount(music)
	youtubeLogin := youtube.NewYouTubeLogin(youtubeAccount)
	mygo.Bind(music, playback, trayControl, caption, mini, island, discord, mediaSession, spotifyAccount, spotifyLogin, youtubeAccount, youtubeLogin, &system.Clipboard{}, system.NewErrorReports(recorder), &system.LyricsExport{})
	if err := mygo.Protocol.Handle("audio", player.Audio{Music: music}); err != nil {
		log.Fatal(err)
	}
	mygo.App.WhenReady(func() {
		engine = tokens.New()
		efficiency.SetIdleCleanup(func() {
			if efficiency.IdleForCleanup() {
				player.ReleaseIdleResources(music)
			}
			engine.ReleaseIdle(efficiency.IdleForCleanup)
		})
		page := mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff}
		if !mygo.IsDev() {
			page.DevTools = mygo.DevToolsDisabled
			page.PreloadScript = `window.addEventListener("contextmenu", event => event.preventDefault(), true);`
		}
		startMinimized := mygo.App.WasOpenedAtLogin() && startupMinimized()
		width, height := 1180, 760
		if runtime.GOOS == "windows" {
			area := mygo.Screen.PrimaryDisplay().WorkArea
			if area.Width > 0 && area.Height > 0 {
				width = max(900, min(width, area.Width-32))
				height = max(600, min(height, area.Height-32))
			}
		}
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:             "WiseWave",
			Width:             width,
			Height:            height,
			MinWidth:          560,
			MinHeight:         440,
			Maximized:         true,
			Hidden:            startMinimized,
			URL:               "/",
			BackgroundColor:   "#111113",
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    80,
			HideWindowButtons: runtime.GOOS == "windows",
			Page:              page,
		})
		if runtime.GOOS == "windows" {
			if err := window.SetIcon(icon); err != nil {
				log.Printf("set main window icon: %v", err)
			}
		}
		window.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) {
			e.PreventDefault()
		})
		window.SetWindowButtonsTheme(mygo.ThemeDark)
		trayControl.window = window
		observeMainWindowVisibility(window)
		mini.parent = window
		caption.attach(window)
		window.OnLeaveFullScreen(func() {
			if trayControl.playerFullscreen {
				if err := PlayerFullscreenChanged.Emit(window, false); err != nil {
					log.Printf("leave player full screen: %v", err)
				}
			}
		})
		show := func() {
			if err := trayControl.Action("open"); err != nil {
				log.Printf("show window: %v", err)
			}
		}
		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID: "wisewave", Icon: icon, ToolTip: "WiseWave",
		})
		if err != nil {
			log.Printf("system tray unavailable: %v", err)
		} else {
			trayControl.tray = tray
			tray.OnClick(show)
			tray.OnRightClick(func() {
				if err := showTrayMenu(trayControl); err != nil {
					log.Printf("tray menu: %v", err)
				}
			})
		}
		window.OnMinimize(func() {
			if trayControl.quitting.Load() {
				return
			}
			if trayControl.miniWhenMinimized.Load() {
				island.close()
				trayControl.autoMini.Store(true)
				mini.Open()
			} else {
				mini.Close()
				trayControl.autoMini.Store(false)
				if !trayControl.islandDisabled.Load() {
					island.open(window)
				}
			}
		})
		window.OnRestore(func() {
			island.close()
			if trayControl.autoMini.Swap(false) {
				mini.Close()
			}
		})
		window.OnShow(func() {
			island.close()
		})
		window.OnClose(func(event *mygo.CloseEvent) {
			if !trayControl.quitting.Load() && trayControl.tray != nil && trayControl.minimizeToTray.Load() {
				event.PreventDefault()
				window.Hide()
				mini.Close()
				trayControl.autoMini.Store(false)
				if !trayControl.islandDisabled.Load() {
					island.open(window)
				}
			} else if !trayControl.quitting.Load() {
				trayControl.quitting.Store(true)
				mygo.App.Quit()
			}
		})
		if startMinimized {
			window.Minimize()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
