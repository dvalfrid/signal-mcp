; Windows installer for signal-mcp (NSIS 3, Unicode), modelled on
; proton-mail-mcp's. Built by `./tools/task.ps1 installer`, which passes:
;   VERSION      e.g. 0.2.0
;   FILEVERSION  e.g. 0.2.0.0
;   SRCDIR       the folder with signal-mcp.exe, LICENSE, README.md,
;                .env.example, THIRD-PARTY-NOTICES.txt, licenses\ and what
;                `install-signal-cli.ps1 -Stage` made: jre\, signal-cli\,
;                signal-cli.cmd, signal-cli.args.in, versions.json
;   OUTFILE      the installer to write
;   COPYRIGHT    the copyright line from LICENSE
;
; Per user, no administrator rights, into the same folder that
; tools/install-signal-cli.ps1 uses. x64 only: libsignal ships no Windows
; ARM64 library.
;
; It never links, registers or otherwise touches a Signal account: linking
; is done by the owner, by hand (docs/design.md section 4). Uninstalling
; removes the program only, never signal-cli's account data.
;
; Plain ASCII only: NSIS reads this file in the Windows code page.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma

!include MUI2.nsh
!include LogicLib.nsh
!include FileFunc.nsh
!include WordFunc.nsh
!include x64.nsh

!define PRODUCT "signal-mcp"
!define PUBLISHER "Code By AB"
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\signal-mcp"
!define REPO "https://github.com/dvalfrid/signal-mcp"
!define SERVER "signal-mcp.exe"

Name "${PRODUCT}"
OutFile "${OUTFILE}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\signal-mcp"
BrandingText "${PRODUCT} ${VERSION}"

VIProductVersion "${FILEVERSION}"
VIFileVersion "${FILEVERSION}"
VIAddVersionKey "ProductName" "${PRODUCT}"
VIAddVersionKey "FileDescription" "${PRODUCT} installer"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "CompanyName" "${PUBLISHER}"
VIAddVersionKey "LegalCopyright" "${COPYRIGHT}"

Var Update ; 1 when an earlier version is installed

!define MUI_ICON "../assets/icon.ico"
!define MUI_UNICON "../assets/icon.ico"
!define MUI_ABORTWARNING

!define MUI_WELCOMEPAGE_TEXT "This installs ${PRODUCT} ${VERSION}, which lets Claude read your Signal messages on this computer, together with signal-cli and a private Java runtime that only signal-cli uses.$\r$\n$\r$\nIt installs for you only and doesn't need administrator rights. It doesn't touch your Signal account: you link it to your phone yourself afterwards."
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipOnUpdate
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "${PRODUCT} ${VERSION} is installed"
!define MUI_FINISHPAGE_TEXT "If this is your first install, link signal-cli to your Signal account yourself, as a linked device, the way Signal Desktop is linked. The setup guide has the steps.$\r$\n$\r$\nYou can remove the link at any time on your phone: Settings, Linked devices."
!define MUI_FINISHPAGE_LINK "Open the setup guide"
!define MUI_FINISHPAGE_LINK_LOCATION "${REPO}/blob/main/docs/design.md#4-setup-done-once-by-the-owner"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "${PRODUCT} is removed"
!define MUI_FINISHPAGE_TEXT "Your Signal account and signal-cli's data are untouched, and so is a .env file with your settings if you made one. To stop this computer receiving your messages, remove the linked device on your phone: Settings, Linked devices."
!insertmacro MUI_UNPAGE_FINISH

!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${IsNativeAMD64}
    MessageBox MB_ICONSTOP "${PRODUCT} needs 64-bit Windows on an Intel or AMD processor: signal-cli's Signal library has no build for Windows on ARM." /SD IDOK
    Abort
  ${EndIf}
  StrCpy $Update 0
  ReadRegStr $0 HKCU "${UNINSTKEY}" "InstallLocation"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\${SERVER}"
    StrCpy $Update 1
  ${EndIf}
FunctionEnd

Function SkipOnUpdate
  ${If} $Update == 1
    Abort
  ${EndIf}
FunctionEnd

; signal-cli's files can't be replaced while it runs (the daemon). A folder
; can't be renamed while a file in it is open, so renaming it there and back
; tells whether it is in use.
!macro WaitUntilFree DIR
  ${If} ${FileExists} "$INSTDIR\${DIR}\*.*"
    ${Do}
      ClearErrors
      Rename "$INSTDIR\${DIR}" "$INSTDIR\${DIR}.inuse"
      ${IfNot} ${Errors}
        Rename "$INSTDIR\${DIR}.inuse" "$INSTDIR\${DIR}"
        ${Break}
      ${EndIf}
      ${IfNot} ${Cmd} `MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "signal-cli is running (its daemon, or a command in a window). Stop it, then choose Retry." /SD IDCANCEL IDRETRY`
        Abort "signal-cli is running."
      ${EndIf}
    ${Loop}
  ${EndIf}
!macroend

; Replaces signal-mcp.exe, which Claude may be running: a running exe can't
; be overwritten, but it can be renamed (proton-mail-mcp issue #139).
!macro Replace NAME
  Delete "$INSTDIR\${NAME}.old*"
  ${If} ${FileExists} "$INSTDIR\${NAME}"
    StrCpy $R0 0
    ${DoWhile} ${FileExists} "$INSTDIR\${NAME}.old$R0"
      IntOp $R0 $R0 + 1
    ${Loop}
    Rename "$INSTDIR\${NAME}" "$INSTDIR\${NAME}.old$R0"
  ${EndIf}
  File "${SRCDIR}\${NAME}"
  Delete "$INSTDIR\${NAME}.old*"
!macroend

; Writes signal-cli.args from the template: @@HOME@@ becomes the install
; folder with forward slashes (in an argfile, a backslash in quotes is an
; escape). The template has short lines: NSIS reads 1024 characters a line.
Function WriteArgs
  ${WordReplace} "$INSTDIR" "\" "/" "+" $R1
  ClearErrors
  FileOpen $R2 "$INSTDIR\signal-cli.args.in" r
  FileOpen $R3 "$INSTDIR\signal-cli.args" w
  ${If} ${Errors}
    Abort "Could not write signal-cli.args."
  ${EndIf}
  ${Do}
    ClearErrors
    FileRead $R2 $R4
    ${If} ${Errors}
      ${Break}
    ${EndIf}
    ${WordReplace} "$R4" "@@HOME@@" "$R1" "+" $R4
    FileWrite $R3 "$R4"
  ${Loop}
  FileClose $R2
  FileClose $R3
  Delete "$INSTDIR\signal-cli.args.in"
FunctionEnd

Section "Install"
  SetOutPath "$INSTDIR"
  !insertmacro WaitUntilFree "jre"
  !insertmacro WaitUntilFree "signal-cli"

  ; A new signal-cli or Java replaces the old one whole, so no files of an
  ; older release are left behind. The .old folders are what
  ; install-signal-cli.ps1 keeps one update back.
  RMDir /r "$INSTDIR\jre"
  RMDir /r "$INSTDIR\signal-cli"
  RMDir /r "$INSTDIR\jre.old"
  RMDir /r "$INSTDIR\signal-cli.old"
  RMDir /r "$INSTDIR\tmp"
  File /r "${SRCDIR}\jre"
  File /r "${SRCDIR}\signal-cli"
  File "${SRCDIR}\signal-cli.cmd"
  File "${SRCDIR}\signal-cli.args.in"
  Call WriteArgs
  File "${SRCDIR}\versions.json"

  !insertmacro Replace "${SERVER}"
  File "${SRCDIR}\LICENSE"
  File "${SRCDIR}\README.md"
  File "${SRCDIR}\.env.example"
  File "${SRCDIR}\THIRD-PARTY-NOTICES.txt"
  File /r "${SRCDIR}\licenses"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  WriteRegStr HKCU "${UNINSTKEY}" "DisplayName" "${PRODUCT}"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTKEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\uninstall.exe,0"
  WriteRegStr HKCU "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTKEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegStr HKCU "${UNINSTKEY}" "URLInfoAbout" "${REPO}"
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTKEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTKEY}" "EstimatedSize" $0
SectionEnd

Section "Uninstall"
  !insertmacro WaitUntilFree "jre"

  ; Claude may still be running the server.
  retry:
  ClearErrors
  Delete "$INSTDIR\${SERVER}"
  ${If} ${Errors}
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Claude is still using ${PRODUCT}. Close Claude Desktop and Claude Code, then choose Retry." /SD IDCANCEL IDRETRY retry
  ${EndIf}
  Delete "$INSTDIR\${SERVER}.old*"

  ; Only what the installer put here. signal-cli keeps the account's keys
  ; and data elsewhere (%USERPROFILE%\.local\share\signal-cli): never
  ; touched. A .env the owner wrote stays too, and with it the folder.
  RMDir /r "$INSTDIR\jre"
  RMDir /r "$INSTDIR\signal-cli"
  RMDir /r "$INSTDIR\tmp"
  RMDir /r "$INSTDIR\licenses"
  Delete "$INSTDIR\signal-cli.cmd"
  Delete "$INSTDIR\signal-cli.args"
  Delete "$INSTDIR\versions.json"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\.env.example"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.txt"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKCU "${UNINSTKEY}"
SectionEnd
