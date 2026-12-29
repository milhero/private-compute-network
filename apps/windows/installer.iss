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
; Without the version, which the list of installed apps shows next to it.
AppVerName={#Name}
AppPublisher=Milan Ronnenberg
AppPublisherURL=https://github.com/milhero/private-compute-network
PrivilegesRequired=lowest
; Where build.ps1 -Install puts the app, too.
DefaultDirName={localappdata}\Programs\{#Name}
; One page before the installation: what gets installed, and the button for it.
DisableWelcomePage=no
DisableProgramGroupPage=yes
DisableDirPage=yes
DisableReadyPage=yes
; It speaks the language of Windows.
ShowLanguageDialog=no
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
WizardSizePercent=100
WizardImageFile=PCN.Tray\Assets\AppIcon.png
WizardImageFileDynamicDark=PCN.Tray\Assets\AppIcon.png
WizardSmallImageFile=PCN.Tray\Assets\AppIcon.png
WizardSmallImageFileDynamicDark=PCN.Tray\Assets\AppIcon.png
SetupIconFile=PCN.Tray\Assets\AppIcon.ico
UninstallDisplayIcon={app}\PCN.Tray.exe
Compression=lzma2/max
SolidCompression=yes
OutputDir=publish
OutputBaseFilename=Private-Compute-Network-Setup{#Suffix}

[Languages]
Name: en; MessagesFile: "compiler:Default.isl"
Name: de; MessagesFile: "compiler:Languages\German.isl"

[Messages]
SetupWindowTitle=%1
en.WizardPreparing=Installing
en.PreparingDesc=This takes a moment.
en.WizardInstalling=Installing
en.InstallingLabel=This takes a moment.
de.WizardPreparing=Installation
de.PreparingDesc=Das dauert einen Moment.
de.WizardInstalling=Installation
de.InstallingLabel=Das dauert einen Moment.

[CustomMessages]
en.About=Installs the app and the command pcn for your Windows account.
de.About=Installiert die App und den Befehl pcn für dein Windows-Konto.
en.Licenses=By installing it you accept the <a id="licenses">licenses</a> of the software it contains.
de.Licenses=Mit der Installation nimmst du die <a id="licenses">Lizenzen</a> der enthaltenen Software an.
en.Done=Installed
de.Done=Installiert
en.Open=&Open app
de.Open=App ö&ffnen
en.Close=&Close
de.Close=&Schließen
en.Next=Go on in the app with “Set up…”.
de.Next=Weiter geht es in der App mit „Einrichten …“.
en.UpdatingAgent=Updating the agent in WSL...
de.UpdatingAgent=Der Agent in WSL wird aktualisiert …
en.InUse=%1 is in use and cannot be replaced.
de.InUse=%1 wird gerade benutzt und lässt sich nicht ersetzen.
en.DeleteLinux=Delete the Linux that ran the jobs as well, with its caches? It is the WSL distribution "pcn".
de.DeleteLinux=Auch das Linux löschen, in dem die Jobs liefen, samt Zwischenspeicher? Es ist die WSL-Distribution „pcn“.

[InstallDelete]
Type: files; Name: "{app}\bin\*.old"

[Files]
; For the link on the first page. First, as Setup unpacks everything before it as well.
Source: "{#App}\THIRD_PARTY_LICENSES"; Flags: dontcopy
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
  WasRunning, KnownHere: Boolean;
  CloseButton: TNewButton;

{ The icon, a heading and a line of text below each other, in place of a picture along the side. }
procedure Arrange(Page: TNewNotebookPage; Icon: TBitmapImage; Heading, Line: TNewStaticText);
var
  Left, Width: Integer;
begin
  Left := ScaleX(40);
  Width := Page.Width - 2 * Left;
  Icon.Anchors := [akLeft, akTop];
  Icon.SetBounds(Left, ScaleY(36), ScaleX(64), ScaleY(64));
  Heading.Font.Size := 16;
  Heading.AutoSize := False;
  Heading.SetBounds(Left, ScaleY(116), Width, ScaleY(32));
  Line.AutoSize := False;
  Line.SetBounds(Left, ScaleY(152), Width, ScaleY(48));
end;

procedure OpenLicenses(Sender: TObject; const Link: String; LinkType: TSysLinkType);
var
  Code: Integer;
begin
  ExtractTemporaryFile('THIRD_PARTY_LICENSES');
  Exec('notepad.exe', '"' + ExpandConstant('{tmp}\THIRD_PARTY_LICENSES') + '"', '', SW_SHOWNORMAL, ewNoWait, Code);
end;

procedure InitializeWizard;
var
  Licenses: TNewLinkLabel;
begin
  KnownHere := DirExists(ExpandConstant('{localappdata}\{#Name}'));
  WizardForm.ClientHeight := WizardForm.ClientHeight - ScaleY(50);
  Arrange(WizardForm.WelcomePage, WizardForm.WizardBitmapImage, WizardForm.WelcomeLabel1, WizardForm.WelcomeLabel2);
  WizardForm.WelcomeLabel1.Caption := '{#Name}';
  WizardForm.WelcomeLabel2.Caption := CustomMessage('About') + #13#10 + 'Version {#Version}';
  Licenses := TNewLinkLabel.Create(WizardForm);
  Licenses.Parent := WizardForm.WelcomePage;
  Licenses.AutoSize := False;
  Licenses.SetBounds(WizardForm.WelcomeLabel2.Left, ScaleY(204), WizardForm.WelcomeLabel2.Width, ScaleY(32));
  Licenses.Caption := CustomMessage('Licenses');
  Licenses.UseVisualStyle := HighContrastActive;
  Licenses.OnLinkClick := @OpenLicenses;
  Arrange(WizardForm.FinishedPage, WizardForm.WizardBitmapImage2, WizardForm.FinishedHeadingLabel, WizardForm.FinishedLabel);
  WizardForm.PageNameLabel.Left := WizardForm.PageDescriptionLabel.Left;
  WizardForm.PageNameLabel.Width := WizardForm.PageDescriptionLabel.Width - ScaleX(40);
  WizardForm.PageDescriptionLabel.Width := WizardForm.PageNameLabel.Width;
  WizardForm.WizardSmallBitmapImage.SetBounds(WizardForm.MainPanel.Width - ScaleX(80), ScaleY(12), ScaleX(40), ScaleY(40));
  WizardForm.FilenameLabel.Visible := False;
end;

procedure CloseWithoutOpening(Sender: TObject);
begin
  if WizardForm.RunList.Items.Count > 0 then WizardForm.RunList.Checked[0] := False;
  WizardForm.NextButton.OnClick(WizardForm.NextButton);
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  if CurPageID = wpWelcome then WizardForm.NextButton.Caption := SetupMessage(msgButtonInstall);
  if CurPageID <> wpFinished then exit;
  WizardForm.FinishedHeadingLabel.Caption := CustomMessage('Done');
  WizardForm.FinishedLabel.Caption := '';
  if not KnownHere then WizardForm.FinishedLabel.Caption := CustomMessage('Next');
  { Two buttons say what a box to tick would. }
  WizardForm.RunList.Visible := False;
  WizardForm.NextButton.Caption := CustomMessage('Open');
  CloseButton := TNewButton.Create(WizardForm);
  CloseButton.Parent := WizardForm;
  CloseButton.SetBounds(WizardForm.CancelButton.Left, WizardForm.CancelButton.Top, WizardForm.CancelButton.Width, WizardForm.CancelButton.Height);
  CloseButton.Anchors := WizardForm.CancelButton.Anchors;
  CloseButton.Caption := CustomMessage('Close');
  CloseButton.Cancel := True;
  CloseButton.OnClick := @CloseWithoutOpening;
  WizardForm.ActiveControl := WizardForm.NextButton;
end;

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
  Result := False;
  if not FileExists(Path) then exit;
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
