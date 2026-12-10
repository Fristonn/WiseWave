BrandingText "WiseWave"
SetFont "Segoe UI" 9
ShowInstDetails hide
DetailsButtonText "Details"

!macro customInstall
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.wisewave.app" "EstimatedSize" $0
!macroend

!include "FileFunc.nsh"

!macro customUnInstall
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 \
    "Also delete your WiseWave data from this PC?$\r$\n$\r$\nThis removes your playlists, liked songs, listening history, downloads, settings and error logs. You can't undo this.$\r$\n$\r$\nChoose No to keep your data for next time." \
    /SD IDNO IDNO keep_wisewave_data
  ClearErrors
  ExecWait '"$INSTDIR\WiseWave.exe" --uninstall-delete-data' $0
  IfErrors warn_wisewave_data
  StrCmp $0 0 keep_wisewave_data
warn_wisewave_data:
  MessageBox MB_OK|MB_ICONEXCLAMATION "Some WiseWave data couldn't be deleted." /SD IDOK
keep_wisewave_data:
  SetOutPath "$TEMP"
  Delete "$INSTDIR\WiseWave.exe"
  Delete "$INSTDIR\assets\windows-platform.svg"
  Delete "$INSTDIR\fonts\figtree-normal-latin-ext.woff2"
  Delete "$INSTDIR\fonts\figtree-normal-latin.woff2"
  Delete "$INSTDIR\fonts\google-sans-flex.ttf"
  Delete "$INSTDIR\fonts\manrope-normal-latin-ext.woff2"
  Delete "$INSTDIR\fonts\manrope-normal-latin.woff2"
  Delete "$INSTDIR\images\icon.png"
  Delete "$INSTDIR\images\liked-songs.png"
  Delete "$INSTDIR\images\lyrics-flipbook.svg"
  Delete "$INSTDIR\images\setup.bmp"
  Delete "$INSTDIR\images\setup.ico"
  Delete "$INSTDIR\images\welcome-profile.jpg"
  Delete "$INSTDIR\images\youtube-liked-music.svg"
  Delete "$INSTDIR\installer.nsh"
  Delete "$INSTDIR\licenses\accompanist-lyrics-license.txt"
  Delete "$INSTDIR\licenses\accompanist-lyrics-notice.txt"
  Delete "$INSTDIR\licenses\chromium-grab-cursor-notice.txt"
  Delete "$INSTDIR\licenses\figtree-license.txt"
  Delete "$INSTDIR\licenses\go-aac-license.txt"
  Delete "$INSTDIR\licenses\go-audio-stream-license.txt"
  Delete "$INSTDIR\licenses\go-m4a-license.txt"
  Delete "$INSTDIR\licenses\google-sans-flex-license.txt"
  Delete "$INSTDIR\licenses\loading-ui-license.txt"
  Delete "$INSTDIR\licenses\manrope-license.txt"
  Delete "$INSTDIR\licenses\simd-license.txt"
  Delete "$INSTDIR\setup-icon.ps1"
  Delete "$INSTDIR\setup.nsi"
  Delete "$INSTDIR\splash.svg"
  RMDir "$INSTDIR\assets"
  RMDir "$INSTDIR\fonts"
  RMDir "$INSTDIR\images"
  RMDir "$INSTDIR\licenses"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  ClearErrors
  Return
!macroend
