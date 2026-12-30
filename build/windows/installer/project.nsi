; SigxorRouter NSIS 安装脚本（NSIS 3.x，Unicode）
;
; 按用户安装（无需管理员）：默认装入 %LOCALAPPDATA%\Programs\SigxorRouter。
; 由 scripts/build-installer.ps1 调用，通过 /D 传入：
;   VERSION / VERSION4 / SRC_EXE / SRC_NOTICE / SRC_DOC / ICON_FILE / OUTFILE
; 本文件必须保存为 UTF-8 with BOM，否则 makensis 按 ANSI 解析中文会乱码。

Unicode true
ManifestDPIAware true

!ifndef VERSION
  !define VERSION "0.8.38"
!endif
!ifndef VERSION4
  !define VERSION4 "${VERSION}.0"
!endif
!ifndef SRC_EXE
  !ifdef ARG_WAILS_AMD64_BINARY
    !define SRC_EXE "${ARG_WAILS_AMD64_BINARY}"
  !else
    !define SRC_EXE "..\..\bin\SigxorRouter.exe"
  !endif
!endif
!ifndef SRC_NOTICE
  !define SRC_NOTICE "..\..\..\NOTICE"
!endif
!ifndef SRC_DOC
  !define SRC_DOC "..\..\..\docs\CONFIGURATION.md"
!endif
!ifndef ICON_FILE
  !define ICON_FILE "..\icon.ico"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\..\dist\installer\SigxorRouter-Setup-${VERSION}-win-x64.exe"
!endif

!include "MUI2.nsh"
!include "LogicLib.nsh"

!define APP_NAME "SigxorRouter"
!define APP_DISPLAY_NAME "燧岚路由"
; 旧版开始菜单英文搜索别名快捷方式（BRAND-05 已取消，仅用于安装 / 卸载清理）
!define LEGACY_SEARCH_ALIAS "Sigxor Router"
!define APP_EXE "SigxorRouter.exe"
!define APP_LEGACY_NAME "FirenebRouter"
!define APP_LEGACY_EXE "FirenebRouter.exe"
!define UNINST_EXE "uninstall.exe"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_NAME}"
!define LEGACY_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${APP_LEGACY_NAME}"
!define LEGACY_UNINST_KEY2 "Software\Microsoft\Windows\CurrentVersion\Uninstall\FirenebFirenebRouter"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define SHORTCUT_DESC "SigxorRouter 燧岚路由：按时段自动切换上游的本地多协议代理"
!define LEGACY_INSTALL_DIR "$LOCALAPPDATA\Programs\${APP_LEGACY_NAME}"
!define LEGACY_INSTALL_DIR_PF "$PROGRAMFILES64\Fireneb\${APP_LEGACY_NAME}"
!define LEGACY_INSTALL_DIR_PF2 "$PROGRAMFILES64\${APP_LEGACY_NAME}"
!define LEGACY_INSTALL_DIR_KEBAB "$LOCALAPPDATA\Programs\fireneb-router"

Name "${APP_DISPLAY_NAME}"
OutFile "${OUTFILE}"
BrandingText "${APP_DISPLAY_NAME} ${VERSION}"
InstallDir "$LOCALAPPDATA\Programs\${APP_NAME}"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"
RequestExecutionLevel user
ShowInstDetails nevershow
ShowUninstDetails nevershow

VIProductVersion "${VERSION4}"
VIAddVersionKey "ProductName" "${APP_NAME}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "${APP_DISPLAY_NAME} 安装程序"
VIAddVersionKey "CompanyName" "燧岚 (FNSoftware)"
VIAddVersionKey "LegalCopyright" "Copyright (c) 2026 pengcunfu"

; ---------- 界面 ----------
!define MUI_ICON "${ICON_FILE}"
!define MUI_UNICON "${ICON_FILE}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "安装 ${APP_DISPLAY_NAME} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "${APP_DISPLAY_NAME}（SigxorRouter）是按时段自动切换上游的本地多协议代理。$\r$\n$\r$\n安装到当前用户目录，无需管理员权限；配置、凭证与统计库保存在安装目录，接入快照保存在「文档\SigxorRouter」。旧版 FirenebRouter 的配置与数据会复制到新目录后继续使用。$\r$\n$\r$\n点击「下一步」继续。"
!define MUI_FINISHPAGE_TITLE "${APP_DISPLAY_NAME} 安装完成"
!define MUI_FINISHPAGE_TEXT "${APP_DISPLAY_NAME} ${VERSION} 已安装到你的电脑。$\r$\n$\r$\n启动后驻留托盘并运行本地代理；开始菜单「SigxorRouter」目录下提供「燧岚路由」入口。"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "立即运行 ${APP_DISPLAY_NAME}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"

; ---------- 组件说明 ----------
LangString DESC_SecMain ${LANG_SIMPCHINESE} "主程序、开始菜单快捷方式与卸载程序。"
LangString DESC_SecDesktop ${LANG_SIMPCHINESE} "在桌面创建 ${APP_DISPLAY_NAME} 快捷方式。"

; ---------- 旧版用户数据只读复制 ----------
!macro MigrateLegacyData LEGACY_DIR
  ${If} ${FileExists} "${LEGACY_DIR}\config.json"
  ${AndIfNot} ${FileExists} "$INSTDIR\config.json"
    CopyFiles /SILENT "${LEGACY_DIR}\config.json" "$INSTDIR"
  ${EndIf}
  ${If} ${FileExists} "${LEGACY_DIR}\pricing.json"
  ${AndIfNot} ${FileExists} "$INSTDIR\pricing.json"
    CopyFiles /SILENT "${LEGACY_DIR}\pricing.json" "$INSTDIR"
  ${EndIf}
  ${IfNot} ${FileExists} "$INSTDIR\keys.json"
    ${If} ${FileExists} "${LEGACY_DIR}\keys.json"
      CopyFiles /SILENT "${LEGACY_DIR}\keys.json" "$INSTDIR"
    ${ElseIf} ${FileExists} "${LEGACY_DIR}\fireneb-router-*-keys.json"
      CopyFiles /SILENT "${LEGACY_DIR}\fireneb-router-*-keys.json" "$INSTDIR"
    ${EndIf}
  ${EndIf}
  ${If} ${FileExists} "${LEGACY_DIR}\data\*.*"
  ${AndIfNot} ${FileExists} "$INSTDIR\data\*.*"
    CreateDirectory "$INSTDIR\data"
    CopyFiles /SILENT "${LEGACY_DIR}\data\*.*" "$INSTDIR\data"
  ${EndIf}
!macroend

; ---------- 清理旧版安装目录（保留数据文件，只删可执行与卸载程序） ----------
!macro CleanLegacyInstallDir LEGACY_DIR LEGACY_EXE
  Delete "${LEGACY_DIR}\${LEGACY_EXE}"
  Delete "${LEGACY_DIR}\${LEGACY_EXE}.bak"
  Delete "${LEGACY_DIR}\${LEGACY_EXE}.rollback"
  Delete "${LEGACY_DIR}\${UNINST_EXE}"
  Delete "${LEGACY_DIR}\NOTICE"
  Delete "${LEGACY_DIR}\CONFIGURATION.md"
  RMDir "${LEGACY_DIR}"
!macroend

; ---------- 安装段 ----------
Section "主程序" SecMain
  SectionIn RO
  SetShellVarContext current

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_LEGACY_EXE} /F'
  Pop $0
  Sleep 300

  ; 清理当前与旧名（FirenebRouter）遗留的开始菜单、桌面快捷方式
  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$SMPROGRAMS\${APP_LEGACY_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_LEGACY_NAME}"
  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_LEGACY_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${LEGACY_SEARCH_ALIAS}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_SEARCH_ALIAS}.lnk"
  Delete "$SMPROGRAMS\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_LEGACY_NAME}.lnk"

  ; 把旧版配置、凭证与统计库复制到新安装目录，保留用户数据
  SetOutPath "$INSTDIR"
  !insertmacro MigrateLegacyData "${LEGACY_INSTALL_DIR}"
  !insertmacro MigrateLegacyData "${LEGACY_INSTALL_DIR_PF}"
  !insertmacro MigrateLegacyData "${LEGACY_INSTALL_DIR_PF2}"
  !insertmacro MigrateLegacyData "${LEGACY_INSTALL_DIR_KEBAB}"

  ; 清理旧名遗留的自启值、卸载项与安装目录中的可执行文件
  DeleteRegValue HKCU "${RUN_KEY}" "${APP_LEGACY_NAME}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY2}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY2}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_PF}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_PF2}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_KEBAB}" "${APP_LEGACY_EXE}"

  SetOutPath "$INSTDIR"
  File "/oname=${APP_EXE}" "${SRC_EXE}"
  File "/oname=NOTICE" "${SRC_NOTICE}"
  File "/oname=CONFIGURATION.md" "${SRC_DOC}"
  WriteUninstaller "$INSTDIR\${UNINST_EXE}"

  ; 开始菜单目录统一为 SigxorRouter（无空格）；目录内只放「燧岚路由.lnk」
  ; 一个启动快捷方式，不再创建英文搜索别名快捷方式。不创建卸载快捷方式，
  ; 卸载走 Windows「设置 > 应用」中的卸载项（BRAND-05）。
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"

  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP_DISPLAY_NAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "燧岚 (FNSoftware)"
  WriteRegStr HKCU "${UNINST_KEY}" "Comments" "SigxorRouter 本地多协议代理"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\${UNINST_EXE}"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\${UNINST_EXE}" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
SectionEnd

; /o：桌面快捷方式为可选组件，默认不勾选，安装器不得默认在桌面创建快捷方式
Section /o "桌面快捷方式" SecDesktop
  SetShellVarContext current
  CreateShortcut "$DESKTOP\${APP_DISPLAY_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0 SW_SHOWNORMAL "" "${SHORTCUT_DESC}"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMain} $(DESC_SecMain)
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} $(DESC_SecDesktop)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

; ---------- 卸载段 ----------
Section "Uninstall"
  SetShellVarContext current

  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_EXE} /F'
  Pop $0
  nsExec::ExecToLog '"$SYSDIR\taskkill.exe" /IM ${APP_LEGACY_EXE} /F'
  Pop $0
  Sleep 300

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\${APP_EXE}.bak"
  Delete "$INSTDIR\${APP_EXE}.rollback"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\CONFIGURATION.md"

  Delete "$SMPROGRAMS\${APP_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  Delete "$SMPROGRAMS\${APP_LEGACY_NAME}\*.lnk"
  RMDir "$SMPROGRAMS\${APP_LEGACY_NAME}"
  Delete "$SMPROGRAMS\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_LEGACY_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${LEGACY_SEARCH_ALIAS}.lnk"
  Delete "$SMPROGRAMS\${LEGACY_SEARCH_ALIAS}.lnk"
  Delete "$SMPROGRAMS\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$DESKTOP\${APP_DISPLAY_NAME}.lnk"
  Delete "$DESKTOP\${APP_LEGACY_NAME}.lnk"

  DeleteRegValue HKCU "${RUN_KEY}" "${APP_NAME}"
  DeleteRegValue HKCU "${RUN_KEY}" "${APP_LEGACY_NAME}"
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY}"
  DeleteRegKey HKCU "${LEGACY_UNINST_KEY2}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY}"
  DeleteRegKey HKLM "${LEGACY_UNINST_KEY2}"

  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_PF}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_PF2}" "${APP_LEGACY_EXE}"
  !insertmacro CleanLegacyInstallDir "${LEGACY_INSTALL_DIR_KEBAB}" "${APP_LEGACY_EXE}"

  Delete "$INSTDIR\${UNINST_EXE}"
  RMDir "$INSTDIR"

  MessageBox MB_YESNO|MB_ICONQUESTION "是否同时删除用户数据（config.json、凭证、统计库与日志）？$\r$\n$\r$\n位置：$INSTDIR 与 $DOCUMENTS\SigxorRouter$\r$\n旧版目录中的配置与文档\FirenebRouter 不会被删除。$\r$\n选择「否」将保留数据，以后重新安装可继续使用。" /SD IDNO IDNO KeepData
  Delete "$INSTDIR\config.json"
  Delete "$INSTDIR\config.json.bak"
  Delete "$INSTDIR\pricing.json"
  Delete "$INSTDIR\keys.json"
  Delete "$INSTDIR\keys.json.bak"
  Delete "$INSTDIR\fireneb-router-*-keys.json"
  RMDir /r "$INSTDIR\data"
  RMDir /r "$INSTDIR\logs"
  RMDir /r "$DOCUMENTS\SigxorRouter"
  RMDir "$INSTDIR"
  KeepData:
SectionEnd
