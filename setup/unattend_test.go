package main

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The real debloat script when the repository has it (package E2), else a stand-in.
func debloatForTest(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "debloat", "pocketagent-debloat.ps1"))
	if err != nil {
		return "function Get-DebloatCatalog { @() }\n"
	}
	return string(b)
}

func choices(mod func(*WindowsChoices)) WindowsChoices {
	c := DefaultWindowsChoices()
	c.AccountName = "Sam & co"
	if mod != nil {
		mod(&c)
	}
	return c
}

// A parsed answer file, with the parts the tests look at.
type parsedUnattend struct {
	Settings []struct {
		Pass       string `xml:"pass,attr"`
		Components []struct {
			Name  string `xml:"name,attr"`
			Inner string `xml:",innerxml"`
		} `xml:"component"`
	} `xml:"settings"`
	Extensions *struct {
		ExtractScript string `xml:"ExtractScript"`
		Files         []struct {
			Path    string `xml:"path,attr"`
			Content string `xml:",chardata"`
		} `xml:"File"`
	} `xml:"Extensions"`
}

func render(t *testing.T, c WindowsChoices) (string, parsedUnattend) {
	t.Helper()
	out, err := RenderAnswerFile(c, debloatForTest(t), "test")
	if err != nil {
		t.Fatal(err)
	}
	var p parsedUnattend
	if err := xml.Unmarshal(out, &p); err != nil {
		t.Fatalf("not valid XML: %v\n%s", err, out)
	}
	return string(out), p
}

func TestAnswerFileNeverTouchesDiskKeyOrChecks(t *testing.T) {
	for _, c := range []WindowsChoices{choices(nil), choices(func(c *WindowsChoices) { *c = WindowsChoices{} })} {
		out, p := render(t, c)
		for _, bad := range []string{"DiskConfiguration", "InstallTo", "WillWipeDisk", "ProductKey", "BypassTPMCheck", "BypassSecureBootCheck", "LabConfig", "AutoLogon"} {
			if strings.Contains(out, bad) {
				t.Errorf("the answer file contains %s", bad)
			}
		}
		for _, s := range p.Settings {
			if s.Pass == "windowsPE" || s.Pass == "offlineServicing" {
				t.Errorf("the answer file has a %s pass: Windows Setup must ask for the disk itself", s.Pass)
			}
		}
		if !IsOurAnswerFile([]byte(out)) {
			t.Error("the marker is missing")
		}
	}
}

func TestAnswerFileLocalAccount(t *testing.T) {
	out, _ := render(t, choices(nil))
	for _, want := range []string{"<Name>Sam &amp; co</Name>", "<HideOnlineAccountScreens>true</HideOnlineAccountScreens>", "<Group>Administrators</Group>", "<Value></Value>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	out, _ = render(t, choices(func(c *WindowsChoices) { c.LocalAccount = false; c.AccountName = "" }))
	if strings.Contains(out, "LocalAccount ") || strings.Contains(out, "HideOnlineAccountScreens") {
		t.Error("an account without the local account choice")
	}
}

func TestAnswerFilePrivacyPage(t *testing.T) {
	out, _ := render(t, choices(nil))
	if !strings.Contains(out, "<ProtectYourPC>3</ProtectYourPC>") {
		t.Error("minimal telemetry should answer the privacy page with everything off")
	}
	out, _ = render(t, choices(func(c *WindowsChoices) { c.MinTelemetry = false }))
	if strings.Contains(out, "ProtectYourPC") {
		t.Error("the privacy page is answered although minimal telemetry is off")
	}
}

func TestAnswerFileCarriesScriptsVerbatim(t *testing.T) {
	debloat := debloatForTest(t)
	_, p := render(t, choices(nil))
	if p.Extensions == nil {
		t.Fatal("no Extensions")
	}
	got := map[string]string{}
	for _, f := range p.Extensions.Files {
		got[f.Path] = strings.TrimPrefix(f.Content, "\n")
	}
	dir := unattendScriptDir + `\`
	if got[dir+"pocketagent-debloat.ps1"] != strings.ReplaceAll(debloat, "\r\n", "\n") {
		t.Error("the debloat script does not come out as it went in")
	}
	if got[dir+"pocketagent-firstlogon.ps1"] != strings.ReplaceAll(firstLogonScript, "\r\n", "\n") {
		t.Error("the first sign-in script does not come out as it went in")
	}
	var ch struct {
		WindowsChoices
		Groups []string `json:"groups"`
	}
	if err := json.Unmarshal([]byte(got[dir+"choices.json"]), &ch); err != nil {
		t.Fatalf("choices.json: %v", err)
	}
	if strings.Join(ch.Groups, ",") != "Apps,Ads,Privacy" || ch.AccountName != "Sam & co" || !ch.Confirm {
		t.Errorf("choices.json: %+v", ch)
	}
	if !strings.Contains(p.Extensions.ExtractScript, "WriteAllText") {
		t.Error("no extract script")
	}
}

func TestAnswerFileGroups(t *testing.T) {
	c := choices(func(c *WindowsChoices) { c.RemoveApps = false; c.MinTelemetry = false })
	if g := strings.Join(c.DebloatGroups(), ","); g != "Ads" {
		t.Errorf("groups %q", g)
	}
	// Only the local account: the first sign-in script comes along for the password, the
	// debloat script does not.
	out, _ := render(t, choices(func(c *WindowsChoices) { c.RemoveApps, c.NoAds, c.MinTelemetry = false, false, false }))
	if strings.Contains(out, "pocketagent-debloat.ps1\"") || !strings.Contains(out, "pocketagent-firstlogon.ps1") {
		t.Error("with only the local account: the first sign-in script, without the debloat script")
	}
	// Nothing at all: no scripts, no first sign-in command.
	out, p := render(t, WindowsChoices{})
	if p.Extensions != nil || strings.Contains(out, "FirstLogonCommands") || strings.Contains(out, "RunSynchronous") {
		t.Error("scripts without any choice")
	}
}

func TestAnswerFileNeedsDebloatScript(t *testing.T) {
	if _, err := RenderAnswerFile(choices(nil), "", "test"); err == nil {
		t.Error("a debloat choice without the debloat script should fail")
	}
	c := choices(func(c *WindowsChoices) { c.RemoveApps, c.NoAds, c.MinTelemetry = false, false, false })
	if _, err := RenderAnswerFile(c, "", "test"); err != nil {
		t.Errorf("only a local account needs no debloat script: %v", err)
	}
}

func TestAnswerFileCommentIsSafe(t *testing.T) {
	render(t, choices(func(c *WindowsChoices) { c.AccountName = "a--b-" }))
}

func TestExtractCommandFitsWindowsLimit(t *testing.T) {
	if len(extractCommand) >= 260 {
		t.Errorf("extract command is %d characters; Windows Setup allows 259", len(extractCommand))
	}
}

func TestValidateAccountName(t *testing.T) {
	for _, ok := range []string{"sam", "Sam K", "pocketagent", "a.b", "Zoë"} {
		if err := ValidateAccountName(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Administrator", "guest", "a/b", "a@b", "...", "abc.", "twentyonecharacters!!", "tab\there"} {
		if ValidateAccountName(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if (WindowsChoices{AccountName: "x"}).Validate() == nil {
		t.Error("a name without a local account")
	}
}

func TestSummaryKeepsStore(t *testing.T) {
	for _, c := range []WindowsChoices{choices(nil), {}} {
		if !strings.Contains(strings.Join(c.Summary(), " "), "Microsoft Store") {
			t.Error("the summary does not say the Store stays")
		}
	}
}

func TestMountOfLabel(t *testing.T) {
	out := "POCKETAGENT /media/user/POCKETAGENT\nPA-WINDOWS /media/user/PA-WINDOWS\nPA-DATA\nMy\\x20Disk /mnt/my\\x20disk\n"
	if got := mountOfLabel(out, "PA-WINDOWS"); got != "/media/user/PA-WINDOWS" {
		t.Errorf("got %q", got)
	}
	if got := mountOfLabel(out, "My Disk"); got != "/mnt/my disk" {
		t.Errorf("got %q", got)
	}
	if got := mountOfLabel(out, "PA-DATA"); got != "" {
		t.Errorf("unmounted: got %q", got)
	}
}
