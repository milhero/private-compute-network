; The installer: the app, the programs for the command line and an entry in PATH, for this user alone, so that
; Windows asks for no administrator. Built with Inno Setup from what build.ps1 published and from a folder
; with pcn.exe, pcn-hub.exe, pcn-agent.exe and linux\, such as dist\windows-amd64:
;
;   ISCC /DVersion=1.2.3 /DArch=x64 /DApp=publish\win-x64 /DPrograms=..\..\dist\windows-amd64 installer.iss
#define Name "Private Compute Network"
#if Arch == "arm64"
  #define Suffix "-arm64"
#else
  #define Suffix ""
#endif

[Setup]
AppId={{6B0C5B0E-6E0D-4C0B-9E0B-3C1D2A7F5E41}
AppName={#Name}
AppVersion={#Version}
AppPublisher=Milan Ronnenberg
AppPublisherURL=https://github.com/milhero/private-compute-network
PrivilegesRequired=lowest
; Where build.ps1 -Install puts the app, too.
DefaultDirName={localappdata}\Programs\{#Name}
DisableProgramGroupPage=yes
DisableDirPage=yes
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
; Not on ARM: the agent runs the programs for Linux in WSL, and those have to fit the processor.
ArchitecturesAllowed=x64os
ArchitecturesInstallIn64BitMode=x64os
#endif
MinVersion=10.0.19041
ChangesEnvironment=yes
CloseApplications=no
WizardStyle=modern dynamic
SetupIconFile=PCN.Tray\Assets\AppIcon.ico
UninstallDisplayIcon={app}\PCN.Tray.exe
Compression=lzma2/max
SolidCompression=yes
OutputDir=publish
OutputBaseFilename=Private-Compute-Network-Setup{#Suffix}

[Languages]
Name: en; MessagesFile: "compiler:Default.isl"
Name: de; MessagesFile: "compiler:Languages\German.isl"

[CustomMessages]
en.UpdatingAgent=Updating the agent in WSL...
de.UpdatingAgent=Der Agent in WSL wird aktualisiert …
en.InUse=%1 is in use and cannot be replaced.
de.InUse=%1 wird gerade benutzt und lässt sich nicht ersetzen.
en.DeleteLinux=Delete the Linux that ran the jobs as well, with its caches? It is the WSL distribution "pcn".
de.DeleteLinux=Auch das Linux löschen, in dem die Jobs liefen, samt Zwischenspeicher? Es ist die WSL-Distribution „pcn“.

[InstallDelete]
Type: files; Name: "{app}\bin\*.old"

[Files]
Source: "{#App}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#Programs}\*"; DestDir: "{app}\bin"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{autoprograms}\{#Name}"; Filename: "{app}\PCN.Tray.exe"

[Registry]
Root: HKCU; Subkey: "Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}\bin"; Check: not OnPath
; "Start with Windows" in the app's settings.
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: none; ValueName: "{#Name}"; Flags: uninsdeletevalue dontcreatekey

[Run]
Filename: "{app}\PCN.Tray.exe"; Description: "{cm:LaunchProgram,{#Name}}"; Flags: nowait postinstall skipifsilent
Filename: "{app}\PCN.Tray.exe"; Parameters: "--background"; Flags: nowait skipifnotsilent; Check: AppWasRunning

[UninstallDelete]
Type: files; Name: "{app}\bin\*.old"

[Code]
const
  HubTask = 'pcn hub';
  AgentTask = 'pcn agent';

var
  WasRunning: Boolean;

function AppWasRunning: Boolean;
begin
  Result := WasRunning;
end;

function Quiet(Program_, Arguments: String): Boolean;
var
  Code: Integer;
begin
  Result := Exec(Program_, Arguments, '', SW_HIDE, ewWaitUntilTerminated, Code) and (Code = 0);
end;

function HasTask(Name: String): Boolean;
begin
  Result := Quiet(ExpandConstant('{sys}\schtasks.exe'), '/Query /TN "' + Name + '"');
end;

{ Ends the program at this path, not others of the same name. False when it did not run. }
function Stop(Path: String): Boolean;
begin
  StringChangeEx(Path, '''', '''''', True);
  Result := Quiet('powershell.exe', '-NoProfile -NonInteractive -Command "$p = Get-Process | Where-Object Path -eq ''' + Path +
    '''; if (-not $p) { exit 1 }; $p | Stop-Process -Force; $p | Wait-Process -Timeout 10"');
end;

function OnPath: Boolean;
var
  Path: String;
begin
  Result := RegQueryStringValue(HKCU, 'Environment', 'Path', Path) and
    (Pos(';' + Uppercase(ExpandConstant('{app}\bin')) + ';', ';' + Uppercase(Path) + ';') > 0);
end;

procedure LeavePath;
var
  Path, Bin: String;
  At: Integer;
begin
  if not RegQueryStringValue(HKCU, 'Environment', 'Path', Path) then exit;
  Bin := ';' + ExpandConstant('{app}\bin');
  At := Pos(Uppercase(Bin) + ';', ';' + Uppercase(Path) + ';');
  if At = 0 then exit;
  Path := ';' + Path;
  Delete(Path, At, Length(Bin));
  if Copy(Path, 1, 1) = ';' then Delete(Path, 1, 1);
  RegWriteExpandStringValue(HKCU, 'Environment', 'Path', Path);
end;

{ Windows does not replace a program that runs, but it lets it be renamed. An editor may have pcn open for
  its assistant, and that one works on until it ends. Returns what went wrong. }
function SetAside(Name: String): String;
var
  Bin: String;
begin
  Bin := ExpandConstant('{app}\bin');
  if FileExists(Bin + '\' + Name) and not RenameFile(Bin + '\' + Name, GenerateUniqueName(Bin, '.old')) then
    Result := FmtMessage(CustomMessage('InUse'), [Bin + '\' + Name]);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  WasRunning := Stop(ExpandConstant('{app}\PCN.Tray.exe'));
  Stop(ExpandConstant('{app}\bin\pcn-hub.exe'));
  Result := SetAside('pcn.exe');
  if Result = '' then Result := SetAside('pcn-hub.exe');
  if Result = '' then Result := SetAside('pcn-agent.exe');
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep <> ssPostInstall then exit;
  { Without this it would start by itself within five minutes. }
  if HasTask(HubTask) then Quiet(ExpandConstant('{sys}\schtasks.exe'), '/Run /TN "' + HubTask + '"');
  if HasTask(AgentTask) then begin
    WizardForm.StatusLabel.Caption := CustomMessage('UpdatingAgent');
    if not Quiet(ExpandConstant('{app}\bin\pcn-agent.exe'), 'service install') then Log('the agent was not updated');
  end;
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Bin: String;
begin
  if CurUninstallStep <> usUninstall then exit;
  Bin := ExpandConstant('{app}\bin');
  Stop(ExpandConstant('{app}\PCN.Tray.exe'));
  if HasTask(AgentTask) then begin
    Quiet(Bin + '\pcn-agent.exe', 'service uninstall');
    if SuppressibleMsgBox(CustomMessage('DeleteLinux'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2, IDNO) = IDYES then
      Quiet(ExpandConstant('{sys}\wsl.exe'), '--unregister pcn');
  end;
  if HasTask(HubTask) then Quiet(Bin + '\pcn-hub.exe', 'service uninstall');
  LeavePath;
end;
