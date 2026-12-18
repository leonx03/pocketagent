// The answer file for a fresh Windows from the stick (package E1, decision 0009): what the
// person chose at home becomes autounattend.xml on the PA-WINDOWS partition. Everything
// here is pure, so the tests can check every choice; unattend_cmd.go asks and writes.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"text/template"
)

// firstLogonScript runs at the first sign-in of the new Windows. It runs the debloat
// script from debloat/ (package E2) with the groups chosen here.
//
//go:embed unattend/pocketagent-firstlogon.ps1
var firstLogonScript string

// Where the answer file puts its scripts on the new Windows.
const unattendScriptDir = `C:\Windows\Setup\Scripts\pocketagent`

// AnswerFileName is the name Windows Setup looks for at the root of a removable drive.
const AnswerFileName = "autounattend.xml"

// unattendMarker is in every answer file this program writes, so it only ever removes or
// replaces its own.
const unattendMarker = "Written by pocketagent-setup windows"

// WindowsChoices is what the person ticks at home. The Microsoft Store is not a choice:
// it always stays (the debloat script's protected list).
type WindowsChoices struct {
	RemoveApps   bool   `json:"removeApps"`   // debloat group Apps, its default items
	NoAds        bool   `json:"noAds"`        // debloat group Ads, its default items
	MinTelemetry bool   `json:"minTelemetry"` // debloat group Privacy, and the OOBE privacy page answered "off"
	LocalAccount bool   `json:"localAccount"` // a local account instead of a Microsoft account
	AccountName  string `json:"accountName,omitempty"`
	Confirm      bool   `json:"confirm"` // the first sign-in shows the list and asks "yes" before it changes anything
}

// DefaultWindowsChoices are the advised choices: everything on, and a question at the
// first sign-in.
func DefaultWindowsChoices() WindowsChoices {
	return WindowsChoices{RemoveApps: true, NoAds: true, MinTelemetry: true, LocalAccount: true, Confirm: true}
}

// DebloatGroups are the groups of the debloat list (debloat/pocketagent-debloat.ps1,
// Get-DebloatCatalog) the first sign-in applies, with their default items.
func (c WindowsChoices) DebloatGroups() []string {
	var g []string
	if c.RemoveApps {
		g = append(g, "Apps")
	}
	if c.NoAds {
		g = append(g, "Ads")
	}
	if c.MinTelemetry {
		g = append(g, "Privacy")
	}
	return g
}

// NeedsFirstLogon: anything to do at the first sign-in (debloat, or a password for the
// new local account).
func (c WindowsChoices) NeedsFirstLogon() bool {
	return len(c.DebloatGroups()) > 0 || c.LocalAccount
}

// Names Windows does not allow for an account (case does not matter).
var reservedAccountNames = []string{"administrator", "guest", "defaultaccount", "wdagutilityaccount", "system", "none", "user", "users", "administrators"}

// ValidateAccountName applies Windows' rules for a local account name.
func ValidateAccountName(name string) error {
	if name == "" {
		return errors.New("the account needs a name")
	}
	if len([]rune(name)) > 20 {
		return errors.New("an account name is at most 20 characters")
	}
	if strings.Trim(name, ". ") == "" {
		return errors.New("an account name cannot be only dots and spaces")
	}
	if strings.HasSuffix(name, ".") {
		return errors.New("an account name cannot end with a dot")
	}
	if i := strings.IndexAny(name, `"/\[]:;|=,+*?<>@%`); i >= 0 {
		return fmt.Errorf("an account name cannot contain %q", name[i])
	}
	for _, r := range name {
		if r < 32 || r == 127 {
			return errors.New("an account name cannot contain control characters")
		}
	}
	for _, n := range reservedAccountNames {
		if strings.EqualFold(name, n) {
			return fmt.Errorf("%q is a name Windows uses itself; pick another", name)
		}
	}
	return nil
}

// Validate checks the choices before anything is written.
func (c WindowsChoices) Validate() error {
	if c.LocalAccount {
		return ValidateAccountName(c.AccountName)
	}
	if c.AccountName != "" {
		return errors.New("an account name without a local account")
	}
	return nil
}

// Summary is the plan in plain words: what the person sees before the file is written,
// and what the answer file carries as a comment at its top.
func (c WindowsChoices) Summary() []string {
	var s []string
	s = append(s, "Windows Setup asks for the language, the edition, the product key (or none) and the disk, as always. Nothing is erased without that screen.")
	if c.LocalAccount {
		s = append(s, fmt.Sprintf("A local administrator account %q, without a Microsoft account. It starts without a password; the first sign-in asks you to set one.", c.AccountName))
	} else {
		s = append(s, "The account: Windows asks, as always (a Microsoft account unless you choose otherwise).")
	}
	if c.MinTelemetry {
		s = append(s, "The privacy settings page is answered with everything off, and diagnostic data is set to required only.")
	} else {
		s = append(s, "The privacy settings page is shown, as always.")
	}
	if c.RemoveApps {
		s = append(s, "Preinstalled apps are removed: the default items of the Apps group of the debloat list.")
	}
	if c.NoAds {
		s = append(s, "Ads and suggestions in Start, Settings, the lock screen, search and File Explorer are turned off: the default items of the Ads group.")
	}
	if c.MinTelemetry {
		s = append(s, "Privacy: the default items of the Privacy group (diagnostic data, advertising ID, activity history, ...).")
	}
	s = append(s, "The Microsoft Store, App Installer (winget), Windows Security and the basic apps always stay.")
	if len(c.DebloatGroups()) > 0 {
		if c.Confirm {
			s = append(s, "At the first sign-in a window shows the list, with these items ticked; you can untick any, and nothing changes before you type yes. A restore point comes first.")
		} else {
			s = append(s, "At the first sign-in a window applies these items without asking (you ticked them here), after a restore point, and shows every change.")
		}
		s = append(s, `The log stays on the new PC, in C:\ProgramData\pocketagent.`)
	}
	return s
}

// unattendFile is one file the answer file carries for the new Windows.
type unattendFile struct {
	Path    string
	Content string
}

// extractCommand runs in the specialize pass, as SYSTEM, and writes every <File> of the
// <Extensions> part to its path. Windows has copied the answer file to Panther by then.
// It must stay under 260 characters (the limit of RunSynchronousCommand's Path).
const extractCommand = `powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "$x=[xml]::new();$x.Load('C:\Windows\Panther\unattend.xml');& ([scriptblock]::Create($x.unattend.Extensions.ExtractScript)) $x"`

// extractScript writes the files: UTF-8 with a byte order mark, so Windows PowerShell 5.1
// reads them as UTF-8, and Windows line endings.
const extractScript = `param($Document)
foreach ($f in $Document.unattend.Extensions.File) {
    $dir = [IO.Path]::GetDirectoryName($f.path)
    [void][IO.Directory]::CreateDirectory($dir)
    $text = $f.InnerText.TrimStart([char]10) -replace '\r?\n', "` + "`r`n" + `"
    [IO.File]::WriteAllText($f.path, $text, [Text.UTF8Encoding]::new($true))
}
`

const firstLogonCommand = `cmd.exe /c start "pocketagent" powershell.exe -NoProfile -ExecutionPolicy Bypass -File ` + unattendScriptDir + `\pocketagent-firstlogon.ps1`

var unattendTemplate = template.Must(template.New("unattend").Funcs(template.FuncMap{"x": xmlText, "a": xmlAttr, "c": xmlComment}).Parse(`<?xml version="1.0" encoding="utf-8"?>
<!--
  {{c .Marker}} ({{c .Version}}): the answer file for the Windows installer on this
  stick's PA-WINDOWS partition. Windows Setup reads it when it starts from this stick.
  Everything it does is below, in plain sight; the scripts it puts on the new Windows are
  at the end, under <Extensions>. Remove it with: pocketagent-setup windows remove

  What it does:
{{- range .Summary}}
  - {{c .}}
{{- end}}

  What it does not do: no disk is chosen or erased (Windows Setup asks), no product key,
  no Secure Boot or TPM check is skipped, no password is stored here.
-->
<unattend xmlns="urn:schemas-microsoft-com:unattend" xmlns:wcm="http://schemas.microsoft.com/WMIConfig/2002/State">
{{- if .Files}}
  <settings pass="specialize">
    <component name="Microsoft-Windows-Deployment" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
      <RunSynchronous>
        <RunSynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>pocketagent: write the first sign-in scripts (Extensions, below) to {{x .ScriptDir}}</Description>
          <Path>{{x .ExtractCommand}}</Path>
        </RunSynchronousCommand>
      </RunSynchronous>
    </component>
  </settings>
{{- end}}
  <settings pass="oobeSystem">
    <component name="Microsoft-Windows-Shell-Setup" processorArchitecture="amd64" publicKeyToken="31bf3856ad364e35" language="neutral" versionScope="nonSxS">
{{- if or .C.LocalAccount .C.MinTelemetry}}
      <OOBE>
{{- if .C.LocalAccount}}
        <HideLocalAccountScreen>true</HideLocalAccountScreen>
        <HideOnlineAccountScreens>true</HideOnlineAccountScreens>
{{- end}}
{{- if .C.MinTelemetry}}
        <ProtectYourPC>3</ProtectYourPC>
{{- end}}
      </OOBE>
{{- end}}
{{- if .C.LocalAccount}}
      <UserAccounts>
        <LocalAccounts>
          <LocalAccount wcm:action="add">
            <Name>{{x .C.AccountName}}</Name>
            <DisplayName>{{x .C.AccountName}}</DisplayName>
            <Group>Administrators</Group>
            <Password>
              <Value></Value>
              <PlainText>true</PlainText>
            </Password>
          </LocalAccount>
        </LocalAccounts>
      </UserAccounts>
{{- end}}
{{- if .Files}}
      <FirstLogonCommands>
        <SynchronousCommand wcm:action="add">
          <Order>1</Order>
          <Description>pocketagent: open the first sign-in window (debloat with your choices, then a password)</Description>
          <CommandLine>{{x .FirstLogonCommand}}</CommandLine>
        </SynchronousCommand>
      </FirstLogonCommands>
{{- end}}
    </component>
  </settings>
{{- if .Files}}
  <Extensions xmlns="https://github.com/leonx03/pocketagent/unattend">
    <ExtractScript>
{{x .ExtractScript}}    </ExtractScript>
{{- range .Files}}
    <File path="{{a .Path}}">
{{x .Content}}</File>
{{- end}}
  </Extensions>
{{- end}}
</unattend>
`))

// xmlText escapes text for XML content and attributes in double quotes, but keeps line
// breaks and quotes in content as they are, so the scripts in the answer file stay readable.
func xmlText(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r\n", "\n")
	return r.Replace(s)
}

func xmlAttr(s string) string {
	return strings.ReplaceAll(xmlText(s), `"`, "&quot;")
}

// xmlComment makes text safe inside an XML comment, where "--" is not allowed.
func xmlComment(s string) string {
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "- -")
	}
	return s
}

// RenderAnswerFile builds autounattend.xml. debloatScript is the content of
// debloat/pocketagent-debloat.ps1 from the stick; it is needed when any debloat group is
// chosen.
func RenderAnswerFile(c WindowsChoices, debloatScript, version string) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var files []unattendFile
	if c.NeedsFirstLogon() {
		if len(c.DebloatGroups()) > 0 && !strings.Contains(debloatScript, "function Get-DebloatCatalog") {
			return nil, errors.New("the debloat script (debloat/pocketagent-debloat.ps1) is missing or not the expected one")
		}
		choices, err := json.MarshalIndent(struct {
			WindowsChoices
			Groups  []string `json:"groups"`
			Version string   `json:"version"`
		}{c, c.DebloatGroups(), version}, "", "  ")
		if err != nil {
			return nil, err
		}
		files = append(files,
			unattendFile{unattendScriptDir + `\choices.json`, string(choices) + "\n"},
			unattendFile{unattendScriptDir + `\pocketagent-firstlogon.ps1`, firstLogonScript})
		if len(c.DebloatGroups()) > 0 {
			files = append(files, unattendFile{unattendScriptDir + `\pocketagent-debloat.ps1`, debloatScript})
		}
	}
	if len(extractCommand) >= 260 {
		return nil, errors.New("internal: the extract command is too long for Windows Setup")
	}
	var b bytes.Buffer
	err := unattendTemplate.Execute(&b, map[string]any{
		"Marker": unattendMarker, "Version": version, "Summary": c.Summary(), "C": c,
		"Files": files, "ScriptDir": unattendScriptDir, "ExtractCommand": extractCommand,
		"ExtractScript": extractScript, "FirstLogonCommand": firstLogonCommand,
	})
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// IsOurAnswerFile tells whether an existing autounattend.xml was written by this program.
func IsOurAnswerFile(content []byte) bool {
	return bytes.Contains(content, []byte(unattendMarker))
}
