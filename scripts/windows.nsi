Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
Name "LectureWave"
OutFile "../release/LectureWave-1.0.3-Windows-x64-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\LectureWave"
SetCompressor lzma
!define REGKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\LectureWave"
!define MUI_ICON "../build/app.ico"
!define MUI_UNICON "../build/app.ico"
!define MUI_WELCOMEPAGE_TITLE "安装 LectureWave 1.0.3"
!define MUI_WELCOMEPAGE_TEXT "请先退出正在运行的 LectureWave。$\r$\n$\r$\nLectureWave 需要 Microsoft Edge WebView2 运行时。首次启动后，请在设置中填写自己的阿里云百炼 API Key。$\r$\n$\r$\n提交转写时，LectureWave 会将本地提取的音频上传至百炼。"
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
 SetOutPath "$INSTDIR\Licenses"
 File "../build/windows/Licenses/*"
 SetOutPath "$INSTDIR"
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 CreateShortcut "$SMPROGRAMS\LectureWave.lnk" "$INSTDIR\LectureWave.exe"
 CreateShortcut "$DESKTOP\LectureWave.lnk" "$INSTDIR\LectureWave.exe"
 WriteRegStr HKCU "${REGKEY}" "DisplayName" "LectureWave"
 WriteRegStr HKCU "${REGKEY}" "DisplayVersion" "1.0.3"
 WriteRegStr HKCU "${REGKEY}" "DisplayIcon" "$INSTDIR\LectureWave.exe"
 WriteRegStr HKCU "${REGKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
SectionEnd
Section "Uninstall"
 Delete "$SMPROGRAMS\LectureWave.lnk"
 Delete "$DESKTOP\LectureWave.lnk"
 Delete "$INSTDIR\LectureWave.exe"
 Delete "$INSTDIR\bin\ffmpeg.exe"
 Delete "$INSTDIR\bin\ffprobe.exe"
 RMDir "$INSTDIR\bin"
 !include "../build/remove-licenses.nsh"
 RMDir "$INSTDIR\Licenses"
 Delete "$INSTDIR\Uninstall.exe"
 RMDir "$INSTDIR"
 DeleteRegKey HKCU "${REGKEY}"
SectionEnd
