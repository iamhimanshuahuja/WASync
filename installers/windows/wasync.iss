; Inno Setup script for WASync. Build: iscc /DAppVersion=0.1.0 installers\windows\wasync.iss
; Per-user install (no admin rights). Data lives in %LOCALAPPDATA%\WASync and
; is never touched by install, upgrade or uninstall.
#ifndef AppVersion
  #define AppVersion "0.1.0"
#endif

[Setup]
AppId={{8C1E0A52-6B2B-4E4D-9E36-2F7F9B1A5C11}
AppName=WASync
AppVersion={#AppVersion}
AppPublisher=WASync
DefaultDirName={localappdata}\Programs\WASync
DefaultGroupName=WASync
PrivilegesRequired=lowest
OutputDir=..\..\dist\windows
OutputBaseFilename=WASync-Setup-{#AppVersion}
SetupIconFile=..\..\apps\local-app\assets\icon.ico
UninstallDisplayIcon={app}\WASync.exe
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
; SignTool=signtool  ; enable in CI once a code-signing certificate is configured

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; Flags: unchecked
Name: "startup"; Description: "Start WASync when I sign in to Windows"; Flags: unchecked

[Files]
Source: "..\..\dist\windows\WASync.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\WASync"; Filename: "{app}\WASync.exe"
Name: "{group}\Uninstall WASync"; Filename: "{uninstallexe}"
Name: "{userdesktop}\WASync"; Filename: "{app}\WASync.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "WASync"; ValueData: """{app}\WASync.exe"" --autostart"; Tasks: startup; Flags: uninsdeletevalue

[Run]
Filename: "{app}\WASync.exe"; Description: "Launch WASync"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{cmd}"; Parameters: "/C taskkill /IM WASync.exe /F"; Flags: runhidden; RunOnceId: "StopWASync"
