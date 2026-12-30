Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
Name "LectureWave"
VIProductVersion "${APP_VERSION}.0"
VIAddVersionKey /LANG=2052 "ProductName" "LectureWave"
VIAddVersionKey /LANG=2052 "ProductVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=2052 "FileDescription" "LectureWave 安装程序"
VIAddVersionKey /LANG=2052 "FileVersion" "${APP_VERSION}"
VIAddVersionKey /LANG=2052 "LegalCopyright" "Copyright (c) 2026 XinkaiHuang01"
OutFile "../release/LectureWave-${APP_VERSION}-Windows-x64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\LectureWave"
SetCompressor lzma
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LectureWave"
!define MUI_ICON "../build/app.ico"
!define MUI_UNICON "../build/app.ico"
!define MUI_WELCOMEPAGE_TITLE "安装 LectureWave ${APP_VERSION}"
!define MUI_WELCOMEPAGE_TEXT "请先退出正在运行的 LectureWave。$\r$\n$\r$\n首次启动后，请点右上角齿轮配置音频转写。大语言模型可单独选配。$\r$\n$\r$\n提交转写时，LectureWave 会将本地提取的音频发送至你选择的服务。"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\LectureWave.exe"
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
 File "../build/windows/LectureWave.exe"
 SetOutPath "$INSTDIR\bin"
 File "../build/windows/bin/*.exe"
 File "../build/windows/bin/*.dll"
 SetOutPath "$INSTDIR\Licenses"
 File "../build/windows/Licenses/*"
 ; Retire files originally supplied by the older installer.
 Delete "$INSTDIR\Licenses\ffmpeg.tar.xz"
 Delete "$INSTDIR\Licenses\lame.tar.gz"
 Delete "$INSTDIR\Licenses\media-windows.sh"
 Delete "$INSTDIR\Licenses\Media.txt"
 SetOutPath "$INSTDIR"
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 CreateShortcut "$SMPROGRAMS\LectureWave.lnk" "$INSTDIR\LectureWave.exe"
 CreateShortcut "$DESKTOP\LectureWave.lnk" "$INSTDIR\LectureWave.exe"
 WriteRegStr HKCU "${REGKEY}" "DisplayName" "LectureWave"
 WriteRegStr HKCU "${REGKEY}" "DisplayVersion" "${APP_VERSION}"
 WriteRegStr HKCU "${REGKEY}" "DisplayIcon" "$INSTDIR\LectureWave.exe"
 WriteRegStr HKCU "${REGKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
 Delete "$SMPROGRAMS\LectureWave.lnk"
 Delete "$DESKTOP\LectureWave.lnk"
 Delete "$INSTDIR\LectureWave.exe"
 Delete "$INSTDIR\bin\ffmpeg.exe"
 Delete "$INSTDIR\bin\ffprobe.exe"
 !include "../build/remove-files.nsh"
 RMDir "$INSTDIR\bin"
 RMDir "$INSTDIR\Licenses"
 Delete "$INSTDIR\Uninstall.exe"
 RMDir "$INSTDIR"
 DeleteRegKey HKCU "${REGKEY}"
SectionEnd
