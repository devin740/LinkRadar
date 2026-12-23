Unicode True
!include "FileFunc.nsh"
!include "MUI2.nsh"
RequestExecutionLevel user
!define MUI_ICON "LinkRadar.ico"
!define MUI_UNICON "LinkRadar.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "out\installer.bmp"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "out\installer.bmp"
!define MUI_ABORTWARNING
SetFont "Microsoft YaHei UI" 9
!define MUI_BGCOLOR "FFFFFF"
!define MUI_TEXTCOLOR "18181B"
!define MUI_INSTFILESPAGE_PROGRESSBAR "smooth"
BrandingText "LinkRadar Desktop  ${VERSION}"
Caption "LinkRadar Desktop  ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "LinkRadar Desktop"
VIAddVersionKey "FileDescription" "LinkRadar Desktop Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "LinkRadar contributors"
Name "LinkRadar Desktop"
OutFile "out\LinkRadar-${VERSION}-${CHANNEL}-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\LinkRadar"
SetCompressor /SOLID lzma
SetCompressorDictSize 32
!define MUI_WELCOMEPAGE_TITLE "欢迎安装 LinkRadar Desktop"
!define MUI_WELCOMEPAGE_TEXT "安装版本  ${VERSION}$\r$\n$\r$\n本程序将为当前用户安装桌面应用、采集服务和本机数据库运行环境。首次启动时可选择本机库或连接服务器。$\r$\n$\r$\n升级前请导出备份，并从托盘菜单完全退出旧版。安装程序会保留已有的资源库和设置。"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\LICENSE"
!define MUI_COMPONENTSPAGE_NODESC
!insertmacro MUI_PAGE_COMPONENTS
!define MUI_DIRECTORYPAGE_TEXT_TOP "请选择空目录，或选择已有的 LinkRadar 程序目录进行升级。本机资源库与程序分开存放。"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "LinkRadar Desktop 安装完成"
!define MUI_FINISHPAGE_TEXT "应用已安装。可以从开始菜单启动 LinkRadar。$\r$\n$\r$\n关闭窗口后，LinkRadar 将留在托盘继续采集。要停止运行，请在托盘菜单选择“完全退出”。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\LinkRadar.exe"
!define MUI_FINISHPAGE_RUN_TEXT "启动 LinkRadar"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_WELCOME
!define MUI_UNCONFIRMPAGE_TEXT_TOP "确定卸载 LinkRadar Desktop？本机资源库、设置和备份将保留。请先从托盘菜单完全退出应用。"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "SimpChinese"
!define APPKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LinkRadar"
!define EDGE "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
InstallDirRegKey HKCU "${APPKEY}" "InstallLocation"
Function .onInit
 ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\${EDGE}" "pv"
 ReadRegStr $1 HKCU "SOFTWARE\${EDGE}" "pv"
 StrCmp $0 "" 0 ready
 StrCmp $1 "" 0 ready
 MessageBox MB_OK|MB_ICONSTOP "需要 Microsoft Edge WebView2 运行时。请安装运行时后重新启动安装程序。" /SD IDOK
 Abort
 ready:
FunctionEnd
Function .onVerifyInstDir
 IfFileExists "$INSTDIR\*.*" 0 valid
 IfFileExists "$INSTDIR\LinkRadar.exe" 0 occupied
 IfFileExists "$INSTDIR\manifest.json" valid occupied
 occupied:
 Abort
 valid:
FunctionEnd
Section "LinkRadar 桌面端、采集服务和本机数据库" core
 SectionIn RO
 SetShellVarContext current
 StrCpy $5 0
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/UPDATE" $1
 IfErrors checkPrevious
 StrCpy $5 90
 ; Fail before writing any files if the previous version is still active.
 checkPrevious:
 ClearErrors
 IfFileExists "$INSTDIR\LinkRadar.exe" 0 checkPreviousAgent
 FileOpen $3 "$INSTDIR\LinkRadar.exe" a
 IfErrors previousBusy
 FileClose $3
 checkPreviousAgent:
 IfFileExists "$INSTDIR\linkradar-agent.exe" 0 checkPreviousPG
 FileOpen $3 "$INSTDIR\linkradar-agent.exe" a
 IfErrors previousBusy
 FileClose $3
 checkPreviousPG:
 IfFileExists "$INSTDIR\pgsql\bin\postgres.exe" 0 writeBundle
 FileOpen $3 "$INSTDIR\pgsql\bin\postgres.exe" a
 IfErrors previousBusy
 FileClose $3
 Goto writeBundle
 previousBusy:
 IntCmp $5 0 showBusy showBusy 0
 IntOp $5 $5 - 1
 Sleep 1000
 Goto checkPrevious
 showBusy:
 MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "请在 LinkRadar 托盘菜单中选择“完全退出”，然后重试。$\r$\nFully quit LinkRadar before upgrading." /SD IDCANCEL IDRETRY checkPrevious
 SetErrorLevel 2
 Abort
 writeBundle:
 SetOutPath "$INSTDIR"
 File /r "out\windows\*"
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/ISOLATED" $1
 IfErrors integrate
 FileOpen $0 "$INSTDIR\.isolated" w
 FileClose $0
 Goto finish
 integrate:
 CreateShortCut "$SMPROGRAMS\LinkRadar.lnk" "$INSTDIR\LinkRadar.exe"
 WriteRegStr HKCU "${APPKEY}" "InstallLocation" "$INSTDIR"
 WriteRegStr HKCU "${APPKEY}" "DisplayName" "LinkRadar Desktop"
 WriteRegStr HKCU "${APPKEY}" "DisplayIcon" '"$INSTDIR\LinkRadar.exe"'
 WriteRegStr HKCU "${APPKEY}" "DisplayVersion" "${VERSION}"
 WriteRegStr HKCU "${APPKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
 finish:
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/UPDATE" $1
 IfErrors normalFinish
 Exec '"$INSTDIR\LinkRadar.exe"'
 normalFinish:
SectionEnd
Section "创建桌面快捷方式" shortcut
 IfFileExists "$INSTDIR\.isolated" done
 ${GetParameters} $0
 ClearErrors
 ${GetOptions} $0 "/UPDATE" $1
 IfErrors makeShortcut
 IfFileExists "$DESKTOP\LinkRadar.lnk" makeShortcut done
 makeShortcut:
 CreateShortCut "$DESKTOP\LinkRadar.lnk" "$INSTDIR\LinkRadar.exe"
 WriteRegDWORD HKCU "${APPKEY}" "DesktopShortcut" 1
 done:
SectionEnd
Section "Uninstall"
 SetShellVarContext current
 StrCpy $2 30
 waitForExit:
 ClearErrors
 IfFileExists "$INSTDIR\LinkRadar.exe" 0 checkAgent
 FileOpen $3 "$INSTDIR\LinkRadar.exe" a
 IfErrors busy
 FileClose $3
 checkAgent:
 IfFileExists "$INSTDIR\linkradar-agent.exe" 0 deleteBinaries
 FileOpen $3 "$INSTDIR\linkradar-agent.exe" a
 IfErrors busy
 FileClose $3
 deleteBinaries:
 Delete "$INSTDIR\linkradar-agent.exe"
 Delete "$INSTDIR\LinkRadar.exe"
 IfFileExists "$INSTDIR\linkradar-agent.exe" busy
 IfFileExists "$INSTDIR\LinkRadar.exe" busy readyToRemove
 busy:
 Sleep 400
 IntOp $2 $2 - 1
 IntCmp $2 0 stillBusy stillBusy waitForExit
 stillBusy:
 MessageBox MB_OK|MB_ICONSTOP "请完全退出 LinkRadar 后重新运行卸载程序。" /SD IDOK
 SetErrorLevel 2
 Abort
 readyToRemove:
 IfFileExists "$INSTDIR\.isolated" skipShell
 ReadRegDWORD $0 HKCU "${APPKEY}" "DesktopShortcut"
 StrCmp $0 1 0 +2
 Delete "$DESKTOP\LinkRadar.lnk"
 DeleteRegKey HKCU "${APPKEY}"
 Delete "$SMPROGRAMS\LinkRadar.lnk"
 skipShell:
 Delete "$INSTDIR\.isolated"
 Delete "$INSTDIR\manifest.json"
 Delete "$INSTDIR\LICENSE"
 Delete "$INSTDIR\NOTICE.md"
 RMDir /r "$INSTDIR\pgsql"
 Delete "$INSTDIR\Uninstall.exe"
 RMDir "$INSTDIR"
SectionEnd
