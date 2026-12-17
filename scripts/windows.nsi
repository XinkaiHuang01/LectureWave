Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
Name "课声"
OutFile "../release/课声-1.0.3-Windows-x64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\LectureWave"
SetCompressor lzma
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LectureWave"
!define MUI_ICON "../build/app.ico"
!define MUI_UNICON "../build/app.ico"
!define MUI_WELCOMEPAGE_TITLE "安装课声 1.0.3"
!define MUI_WELCOMEPAGE_TEXT "请先退出正在运行的课声。$\r$\n$\r$\n课声需要 Microsoft Edge WebView2 运行时。首次启动后，请在设置中填写自己的阿里云百炼 API Key。$\r$\n$\r$\n提交转写时，课声会将本地提取的音频上传至百炼。"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\课声.exe"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
Function .onInit
 ${IfNot} ${RunningX64}
 ${OrIfNot} ${AtLeastWin10}
  MessageBox MB_OK "请使用 64 位 Windows 10 或更高版本。"
  Abort
 ${EndIf}
FunctionEnd
Section
 SetOutPath "$INSTDIR"
 File "../build/windows/课声.exe"
 SetOutPath "$INSTDIR\bin"
 File "../build/windows/bin/*.exe"
 SetOutPath "$INSTDIR\Licenses"
 File "../build/windows/Licenses/*"
 SetOutPath "$INSTDIR"
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 CreateShortcut "$SMPROGRAMS\课声.lnk" "$INSTDIR\课声.exe"
 CreateShortcut "$DESKTOP\课声.lnk" "$INSTDIR\课声.exe"
 WriteRegStr HKCU "${REGKEY}" "DisplayName" "课声"
 WriteRegStr HKCU "${REGKEY}" "DisplayVersion" "1.0.3"
 WriteRegStr HKCU "${REGKEY}" "DisplayIcon" "$INSTDIR\课声.exe"
 WriteRegStr HKCU "${REGKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
 Delete "$SMPROGRAMS\课声.lnk"
 Delete "$DESKTOP\课声.lnk"
 Delete "$INSTDIR\课声.exe"
 Delete "$INSTDIR\bin\ffmpeg.exe"
 Delete "$INSTDIR\bin\ffprobe.exe"
 RMDir "$INSTDIR\bin"
 !include "../build/remove-licenses.nsh"
 RMDir "$INSTDIR\Licenses"
 Delete "$INSTDIR\Uninstall.exe"
 RMDir "$INSTDIR"
 DeleteRegKey HKCU "${REGKEY}"
SectionEnd
