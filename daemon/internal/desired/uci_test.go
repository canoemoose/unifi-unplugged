package desired

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"unifi-unplugged/daemon/internal/hosttools"
)

const (
	mac2 = "00:00:5e:00:53:11"

	mainSection = "config main 'main'\n\toption enabled '1'\n\toption inform_host 'unifi'\n\tlist spare 'a b'\n\tlist spare 'it'\\''s'\n"
)

// eachUCI runs a test with the real uci of each OpenWrt release.
func eachUCI(t *testing.T, content string, do func(t *testing.T, u *UCI)) {
	for _, r := range hosttools.Releases {
		t.Run(r, func(t *testing.T) {
			hosttools.UCI(t, r)
			dir := t.TempDir()
			if content != "" {
				if err := os.WriteFile(filepath.Join(dir, "unplugged"), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			do(t, open(t, dir))
		})
	}
}

func open(t *testing.T, dir string) *UCI {
	t.Helper()
	u, err := NewUCI(dir, "unplugged")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (u *UCI) text(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(u.file.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func save(t *testing.T, u *UCI, mac string, c Config) {
	t.Helper()
	if err := u.Save(mac, c); err != nil {
		t.Fatal(err)
	}
}

func wantConfig(t *testing.T, u *UCI, mac string, want Config) {
	t.Helper()
	got, err := u.Load(mac)
	if err != nil || got == nil || !got.Equal(want) {
		t.Errorf("got %+v, %v\nwant %+v\n%s", got, err, want, u.text(t))
	}
}

func full() Config {
	c := Default()
	c.LED = false
	c.Ports[0].Name = "Uplink"
	c.Ports[1] = Port{Port: 2, Name: "FOH", Mode: Access, VLAN: 20, Enabled: true, Isolated: true}
	c.Ports[2] = Port{Port: 3, Mode: Access, VLAN: 4094}
	c.Ports[3].Enabled = false
	c.Mirror = &Mirror{Source: 5, Dest: 4}
	return c
}

func TestUCIRoundTrip(t *testing.T) {
	eachUCI(t, "", func(t *testing.T, u *UCI) {
		if c, err := u.Load(mac); c != nil || err != nil {
			t.Fatalf("none yet: %v, %v", c, err)
		}
		save(t, u, mac, full())
		save(t, u, mac2, Default())
		for _, u := range []*UCI{u, open(t, u.file.Dir)} { // as saved, and as after a restart
			wantConfig(t, u, mac, full())
			wantConfig(t, u, mac2, Default())
		}
		for _, name := range []string{"Café", "Stage left", "it's", "''", `"FOH"`, `a\b`, `\`, `\'`, "#1", "$(reboot)", "`x`",
			"a;b", "50%", "Bühne 日本", "-n", "a = b", "config port", strings.Repeat("é", maxName)} {
			c := full()
			c.Ports[4].Name = name
			save(t, u, mac, c)
			wantConfig(t, open(t, u.file.Dir), mac, c)
			// What uci itself makes of it, not only our own reader.
			cmd := exec.Command("uci", "-c", u.file.Dir, "get", "unplugged.@port[4].name")
			if out, err := cmd.Output(); err != nil || string(out) != name+"\n" {
				t.Errorf("uci reads %q as %q, %v", name, out, err)
			}
		}
	})
}

func TestUCILeavesTheRestAlone(t *testing.T) {
	eachUCI(t, mainSection, func(t *testing.T, u *UCI) {
		save(t, u, mac, full())
		save(t, u, mac2, full())
		mark := strings.Replace(u.text(t), "option mac '"+mac+"'", "option mac '"+strings.ToUpper(mac)+"'\n\toption name 'Flex A'", 1)
		if err := os.WriteFile(u.file.Path(), []byte(mark), 0o600); err != nil {
			t.Fatal(err)
		}
		save(t, u, mac, Default())
		text := u.text(t)
		wantConfig(t, u, mac, Default())
		wantConfig(t, u, mac2, full())
		if !strings.Contains(text, "'Flex A'") || !strings.Contains(text, "\tlist spare 'a b'\n\tlist spare 'it'\\''s'\n") ||
			!strings.HasPrefix(strings.TrimSpace(text), "config main 'main'") {
			t.Errorf("something else in the file changed:\n%s", text)
		}
		if strings.Index(text, strings.ToUpper(mac)) > strings.Index(text, mac2) {
			t.Error("the switches changed places")
		}
		for range 2 {
			if err := u.Delete(mac); err != nil {
				t.Error(err)
			}
		}
		if c, err := u.Load(mac); c != nil || err != nil || strings.Contains(strings.ToLower(u.text(t)), mac) {
			t.Errorf("not deleted: %v, %v\n%s", c, err, u.text(t))
		}
		wantConfig(t, u, mac2, full())
	})
}

func TestUCIChanged(t *testing.T) {
	eachUCI(t, mainSection, func(t *testing.T, u *UCI) {
		want := func(want bool) {
			t.Helper()
			if got, err := u.Changed(); err != nil || got != want {
				t.Errorf("changed: %v, %v, want %v", got, err, want)
			}
		}
		want(false)
		save(t, u, mac, full())
		want(false)
		if out, err := exec.Command("uci", "-c", u.file.Dir, "-t", t.TempDir(), "set", "unplugged.main.enabled=0").CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		want(false) // not committed
		os.WriteFile(u.file.Path(), []byte(strings.Replace(u.text(t), "'20'", "'21'", 1)), 0o600)
		save(t, u, mac2, full()) // must not hide the edit
		want(true)
		want(false)
		if err := u.Delete(mac2); err != nil {
			t.Fatal(err)
		}
		want(false)
	})
}

func TestUCIRefusesBadEdits(t *testing.T) {
	eachUCI(t, "", func(t *testing.T, u *UCI) {
		save(t, u, mac, full())
		save(t, u, mac2, full())
		good := u.text(t) // the first match below is in the first switch
		for name, change := range map[string][2]string{
			"misspelt":           {"option isolated", "option isolate"},
			"missing enabled":    {"\toption enabled '1'\n", ""},
			"missing led":        {"\toption led '0'\n", ""},
			"odd flag":           {"option enabled '1'", "option enabled 'maybe'"},
			"empty flag":         {"option enabled '1'", "option enabled ''"},
			"VLAN 0":             {"option vlan '20'", "option vlan '0'"},
			"text VLAN":          {"option vlan '20'", "option vlan 'show'"},
			"VLAN on a trunk":    {"option mode 'access'", "option mode 'trunk'"},
			"a port twice":       {"option idx '1'", "option idx '2'"},
			"a list":             {"option mode 'access'", "list mode 'access'"},
			"port of nobody":     {"option switch '" + mac + "'", "option switch 'x'"},
			"no switch section":  {"option mac '" + mac + "'", "option mac 'x'"},
			"two switches alike": {"config port", "config switch\n\toption mac '" + mac + "'\n\toption led '1'\n\nconfig port"},
		} {
			bad := strings.Replace(good, change[0], change[1], 1)
			if bad == good {
				t.Fatalf("%s: the test changed nothing in\n%s", name, good)
			}
			os.WriteFile(u.file.Path(), []byte(bad), 0o600)
			if c, err := u.Load(mac); err == nil {
				t.Errorf("%s was accepted: %+v", name, c)
			}
			wantConfig(t, u, mac2, full()) // the other switch is not affected
		}
		// A file uci itself cannot read is left as it is, not written over.
		broken := strings.Replace(good, "config port", "config 'port", 1)
		os.WriteFile(u.file.Path(), []byte(broken), 0o600)
		if _, err := u.Load(mac); err == nil {
			t.Error("a broken file was accepted")
		}
		if u.Save(mac, Default()) == nil || u.Delete(mac) == nil || u.text(t) != broken {
			t.Error("a broken file was written over")
		}
	})
}

func TestUCITakesHandWrittenStyles(t *testing.T) {
	text := "config switch\n  option mac " + strings.ToUpper(strings.ReplaceAll(mac, ":", "-")) + " # comment\n  option led on\n"
	for _, p := range []string{"5", "3", "1", "4", "2"} {
		text += "config port\n option switch \"" + mac + "\"\n option idx " + p + "\n option mode trunk\n option enabled yes\n"
	}
	eachUCI(t, text, func(t *testing.T, u *UCI) { wantConfig(t, u, mac, Default()) })
}

func TestUCISaveRefusesNonsense(t *testing.T) {
	eachUCI(t, mainSection, func(t *testing.T, u *UCI) {
		c := Default()
		c.Ports[1].Name = "a\nb"
		if u.Save(mac, c) == nil || u.text(t) != mainSection {
			t.Error("a name with a line break was saved")
		}
	})
}

// A mode set by the administrator must survive, and uci must leave nothing else
// in the folder.
func TestUCIFile(t *testing.T) {
	eachUCI(t, mainSection, func(t *testing.T, u *UCI) {
		save(t, u, mac, full())
		i, err := os.Stat(u.file.Path())
		if err != nil || i.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, %v", i.Mode(), err)
		}
		if e, _ := os.ReadDir(u.file.Dir); len(e) != 1 {
			t.Errorf("left in the folder: %v", e)
		}
	})
}

func TestUCINames(t *testing.T) {
	eachUCI(t, mainSection, func(t *testing.T, u *UCI) {
		want := func(name string) {
			t.Helper()
			if got, err := open(t, u.file.Dir).Name(mac); got != name || err != nil {
				t.Errorf("the name is %q, %v, want %q", got, err, name)
			}
		}
		want("")
		if err := u.SaveName(mac, "Flex Café"); err != nil {
			t.Fatal(err)
		}
		want("Flex Café")
		if c, err := u.Load(mac); c != nil || err != nil {
			t.Errorf("a name alone is not a config: %v, %v", c, err)
		}
		if changed, _ := u.Changed(); changed {
			t.Error("our own save counts as an edit")
		}
		save(t, u, mac, full())
		wantConfig(t, u, mac, full())
		want("Flex Café")
		if err := u.SaveName(mac, "Rack"); err != nil {
			t.Fatal(err)
		}
		wantConfig(t, u, mac, full())
		want("Rack")
		if u.SaveName(mac, "a\nconfig port") == nil || u.SaveName(mac, strings.Repeat("x", 33)) == nil {
			t.Error("a bad name was saved")
		}
		if err := u.SaveName(mac, ""); err != nil {
			t.Fatal(err)
		}
		want("")
		wantConfig(t, u, mac, full())
		if u.Delete(mac); strings.Contains(u.text(t), mac) {
			t.Error("something is left")
		}

		if err := u.SaveMain("log_level", "debug"); err != nil {
			t.Fatal(err)
		}
		if s := u.text(t); !strings.Contains(s, "option log_level 'debug'") || !strings.Contains(s, "option inform_host 'unifi'") {
			t.Errorf("main section:\n%s", s)
		}
	})
}

func TestManualVLANIsKept(t *testing.T) {
	c := full()
	c.Ports[1] = Port{Port: 2, Mode: Access, VLAN: 40, Manual: true, Enabled: true}
	eachUCI(t, "", func(t *testing.T, u *UCI) {
		save(t, u, mac, c)
		wantConfig(t, u, mac, c)
		if s := u.text(t); strings.Count(s, "option manual '1'") != 1 {
			t.Errorf("it is only for the port it is about:\n%s", s)
		}
	})
	b, _ := json.Marshal(c)
	if got, err := Parse(b); err != nil || !got.Equal(c) {
		t.Errorf("as JSON: %+v, %v", got, err)
	}
	c.Ports[1].Mode, c.Ports[1].VLAN = Trunk, 0
	if c.Check() == nil {
		t.Error("a trunk took it")
	}
}
