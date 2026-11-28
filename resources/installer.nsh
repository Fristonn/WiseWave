BrandingText "WiseWave"
SetFont "Segoe UI" 9
ShowInstDetails hide
DetailsButtonText "Details"

!macro customInstall
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.wisewave.app" "EstimatedSize" $0
!macroend

!include "FileFunc.nsh"
