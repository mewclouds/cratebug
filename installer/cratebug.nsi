Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "WordFunc.nsh"
!include "FileFunc.nsh"

!ifndef VERSION
  !error "Pass /DVERSION=x.y.z"
!endif
!ifndef STAGE
  !error "Pass /DSTAGE=<folder holding the program files>"
!endif
!ifndef RUNTIME
  !error "Pass /DRUNTIME=<.NET runtime installer>"
!endif
!ifndef RUNTIME_VERSION
  !error "Pass /DRUNTIME_VERSION=x.y.z"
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
!define DOTNET_ROOT "SOFTWARE\dotnet\Setup\InstalledVersions\x64"
!define DOTNET_KEY "${DOTNET_ROOT}\sharedfx\Microsoft.NETCore.App"
!define RUNTIME_MINIMUM "10.0.0"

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
  File "${STAGE}\Pakvals.exe"
  File "${STAGE}\Pakvals.dll"
  File "${STAGE}\Pakvals.deps.json"
  File "${STAGE}\Pakvals.runtimeconfig.json"
  File "${STAGE}\LICENSE"
  File "${STAGE}\Pakvals-LICENSE"
  File "${STAGE}\Pakvals-NOTICE.md"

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

  Call EnsureRuntime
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

; Sets $0 to 1 when a registered x64 runtime has its required files.
Function HasRuntime
  ; The x64 runtime can be registered in the 32-bit registry view.
  SetRegView 32
  Call HasRuntimeInView
  ${If} $0 = 0
    SetRegView 64
    Call HasRuntimeInView
    SetRegView 32
  ${EndIf}
FunctionEnd

!macro CheckRuntime hive
  ReadRegStr $4 ${hive} "${DOTNET_ROOT}" "InstallLocation"
  ${If} $4 == ""
    StrCpy $4 "$PROGRAMFILES64\dotnet"
  ${EndIf}
  ClearErrors
  StrCpy $1 0
  ${Do}
    EnumRegValue $2 ${hive} "${DOTNET_KEY}" $1
    ${If} ${Errors}
      ${Break}
    ${EndIf}
    ${VersionCompare} "$2" "${RUNTIME_MINIMUM}" $3
    ${If} $3 != 2
      ; An uninstall can leave the version registered and the folder partially populated.
      StrCpy $3 "$4\shared\Microsoft.NETCore.App\$2"
      ${If} ${FileExists} "$3\Microsoft.NETCore.App.deps.json"
      ${AndIf} ${FileExists} "$3\coreclr.dll"
      ${AndIf} ${FileExists} "$3\hostpolicy.dll"
      ${AndIf} ${FileExists} "$3\System.Private.CoreLib.dll"
        StrCpy $0 1
        ${Break}
      ${EndIf}
    ${EndIf}
    IntOp $1 $1 + 1
  ${Loop}
!macroend

Function HasRuntimeInView
  Push $1
  Push $2
  Push $3
  Push $4
  StrCpy $0 0
  !insertmacro CheckRuntime HKLM
  ${If} $0 = 0
    !insertmacro CheckRuntime HKCU
  ${EndIf}
  Pop $4
  Pop $3
  Pop $2
  Pop $1
FunctionEnd

Function EnsureRuntime
  Call HasRuntime
  ${If} $0 = 1
    DetailPrint "The .NET runtime is already installed."
    Return
  ${EndIf}
  MessageBox MB_YESNO|MB_ICONQUESTION "${APP_NAME} needs the .NET ${RUNTIME_MINIMUM} runtime to inspect mods.$\n$\nInstall it now? Windows will ask for administrator rights." /SD IDYES IDNO done
  SetOutPath "$TEMP"
  File /oname=dotnet-runtime.exe "${RUNTIME}"
  DetailPrint "Installing the .NET ${RUNTIME_VERSION} runtime..."
  ExecShellWait "runas" "$TEMP\dotnet-runtime.exe" "/install /quiet /norestart"
  ${If} ${Errors}
    Goto missing
  ${EndIf}
  StrCpy $1 0
  ${Do}
    Call HasRuntime
    ${If} $0 = 1
      ${Break}
    ${EndIf}
    IntOp $1 $1 + 1
    ${If} $1 > 60
      ${Break}
    ${EndIf}
    Sleep 1000
  ${Loop}
  ${If} $0 = 1
    DetailPrint "The .NET runtime is installed."
    Return
  ${EndIf}
  missing:
  MessageBox MB_OK|MB_ICONEXCLAMATION "The .NET runtime was not installed. ${APP_NAME} will list mods by file name until it is installed." /SD IDOK
  done:
FunctionEnd

Function un.onInit
  MessageBox MB_ICONQUESTION|MB_YESNO "Remove ${APP_NAME} and its files?" /SD IDYES IDYES +2
  Abort
FunctionEnd
