Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

!ifndef VERSION
  !error "Pass /DVERSION=x.y.z"
!endif
!ifndef STAGE
  !error "Pass /DSTAGE=<folder holding the program files>"
!endif
!ifndef OUT
  !error "Pass /DOUT=<installer path>"
!endif

!define APP_NAME "Cratebug"
!define APP_PUBLISHER "mewclouds"
!define APP_EXE "cratebug.exe"
!define APP_ICON "cratebug.ico"
!define APP_KEY "Software\Cratebug"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Cratebug"

Name "${APP_NAME} ${VERSION}"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Cratebug"
InstallDirRegKey HKCU "${APP_KEY}" "InstallDir"
RequestExecutionLevel user

VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "FileDescription" "${APP_NAME} installer"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "${APP_PUBLISHER}"
VIAddVersionKey "LegalCopyright" "MIT License"

!define MUI_ABORTWARNING
!define MUI_ICON "${STAGE}\${APP_ICON}"
!define MUI_UNICON "${STAGE}\${APP_ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "Start ${APP_NAME}"
!define MUI_FINISHPAGE_SHOWREADME
!define MUI_FINISHPAGE_SHOWREADME_TEXT "Create a desktop shortcut"
!define MUI_FINISHPAGE_SHOWREADME_FUNCTION CreateDesktopShortcut
!define MUI_FINISHPAGE_NOAUTOCLOSE

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_LANGUAGE "English"

Section "${APP_NAME}" SecMain
  SectionIn RO
  SetOutPath "$INSTDIR"
  File "${STAGE}\${APP_EXE}"
  File "${STAGE}\${APP_ICON}"
  File "${STAGE}\LICENSE"

  ; Remove leftover Pakvals worker files from older releases.
  Delete "$INSTDIR\Pakvals.exe"
  Delete "$INSTDIR\Pakvals.dll"
  Delete "$INSTDIR\Pakvals.deps.json"
  Delete "$INSTDIR\Pakvals.runtimeconfig.json"
  Delete "$INSTDIR\Pakvals-LICENSE"
  Delete "$INSTDIR\Pakvals-NOTICE.md"

  CreateDirectory "$SMPROGRAMS\Cratebug"
  CreateShortcut "$SMPROGRAMS\Cratebug\Cratebug.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_ICON}"
  CreateShortcut "$SMPROGRAMS\Cratebug\Uninstall.lnk" "$INSTDIR\Uninstall.exe"

  WriteRegStr HKCU "${APP_KEY}" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" "$0"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
SectionEnd

Section "Uninstall"
  ; Restore any nxm:// handler Cratebug displaced and remove its Nexus key.
  IfFileExists "$INSTDIR\${APP_EXE}" 0 +2
    ExecWait '"$INSTDIR\${APP_EXE}" --uninstall-cleanup'
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\${APP_ICON}"
  Delete "$INSTDIR\Pakvals.exe"
  Delete "$INSTDIR\Pakvals.dll"
  Delete "$INSTDIR\Pakvals.deps.json"
  Delete "$INSTDIR\Pakvals.runtimeconfig.json"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\Pakvals-LICENSE"
  Delete "$INSTDIR\Pakvals-NOTICE.md"
  Delete "$INSTDIR\*.cratebug-old"
  Delete "$INSTDIR\*.cratebug-new"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Cratebug\Cratebug.lnk"
  Delete "$SMPROGRAMS\Cratebug\Uninstall.lnk"
  RMDir "$SMPROGRAMS\Cratebug"
  Delete "$DESKTOP\Cratebug.lnk"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  DeleteRegKey HKCU "${APP_KEY}"
SectionEnd

Function CreateDesktopShortcut
  CreateShortcut "$DESKTOP\Cratebug.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_ICON}"
FunctionEnd

Function un.onInit
  MessageBox MB_ICONQUESTION|MB_YESNO "Remove ${APP_NAME} and its files?" /SD IDYES IDYES +2
  Abort
FunctionEnd
