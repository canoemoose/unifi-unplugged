package desired

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mac = "00:00:5e:00:53:10"

func TestDefaultIsAccepted(t *testing.T) {
	c := Default()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(b)
	if err != nil || !got.Equal(c) {
		t.Errorf("got %+v, %v", got, err)
	}
	for n := 1; n <= Ports; n++ {
		if err := c.CheckManagement(n); err != nil {
			t.Error(err)
		}
	}
}

func TestCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Config)
		ok   bool
	}{
		"access":            {func(c *Config) { c.Ports[1].Mode, c.Ports[1].VLAN = Access, 1 }, true},
		"highest VLAN":      {func(c *Config) { c.Ports[1].Mode, c.Ports[1].VLAN = Access, 4094 }, true},
		"VLAN too high":     {func(c *Config) { c.Ports[1].Mode, c.Ports[1].VLAN = Access, 4095 }, false},
		"negative VLAN":     {func(c *Config) { c.Ports[1].Mode, c.Ports[1].VLAN = Access, -1 }, false},
		"access, no VLAN":   {func(c *Config) { c.Ports[1].Mode = Access }, false},
		"trunk with a VLAN": {func(c *Config) { c.Ports[1].VLAN = 20 }, false},
		"no mode":           {func(c *Config) { c.Ports[1].Mode = "" }, false},
		"too few ports":     {func(c *Config) { c.Ports = c.Ports[:4] }, false},
		"too many ports":    {func(c *Config) { c.Ports = append(c.Ports, Port{Port: 6, Mode: Trunk}) }, false},
		"a port twice":      {func(c *Config) { c.Ports[1].Port = 1 }, false},
		"mirror":            {func(c *Config) { c.Mirror = &Mirror{Source: 1, Dest: 3} }, true},
		"mirror to itself":  {func(c *Config) { c.Mirror = &Mirror{Source: 3, Dest: 3} }, false},
		"mirror to port 6":  {func(c *Config) { c.Mirror = &Mirror{Source: 3, Dest: 6} }, false},
		"mirror from 0":     {func(c *Config) { c.Mirror = &Mirror{Dest: 3} }, false},
		"name":              {func(c *Config) { c.Ports[1].Name = "Stage left (FOH) = 2" }, true},
		"longest name":      {func(c *Config) { c.Ports[1].Name = strings.Repeat("a", 32) }, true},
		"name too long":     {func(c *Config) { c.Ports[1].Name = strings.Repeat("a", 33) }, false},
		"line break":        {func(c *Config) { c.Ports[1].Name = "a\nswitch.port.1.pvid=2" }, false},
		"carriage return":   {func(c *Config) { c.Ports[1].Name = "a\rb" }, false},
		"accent":            {func(c *Config) { c.Ports[1].Name = strings.Repeat("é", 32) }, true},
		"unseen line break": {func(c *Config) { c.Ports[1].Name = "a\u2028b" }, false},
		"broken text":       {func(c *Config) { c.Ports[1].Name = "a\xff" }, false},
		"space at the end":  {func(c *Config) { c.Ports[1].Name = "a " }, false},
	} {
		c := Default()
		tc.edit(&c)
		if err := c.Check(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckManagement(t *testing.T) {
	for name, edit := range map[string]func(*Config, *Port){
		"access on VLAN 1": func(_ *Config, p *Port) { p.Mode, p.VLAN = Access, 1 },
		"off":              func(_ *Config, p *Port) { p.Enabled = false },
		"isolated":         func(_ *Config, p *Port) { p.Isolated = true },
		"mirror dest":      func(c *Config, p *Port) { c.Mirror = &Mirror{Source: p.Port%Ports + 1, Dest: p.Port} },
	} {
		for n := 1; n <= Ports; n++ {
			c := Default()
			edit(&c, &c.Ports[n-1])
			for mgmt := 1; mgmt <= Ports; mgmt++ {
				if err := c.CheckManagement(mgmt); (err != nil) != (mgmt == n) {
					t.Errorf("%s on port %d, link on port %d: %v", name, n, mgmt, err)
				}
			}
		}
	}
	c := Default()
	c.Mirror = &Mirror{Source: 1, Dest: 3}
	if err := c.CheckManagement(1); err != nil {
		t.Errorf("the link to the router may be copied: %v", err)
	}
}

func TestParseRefusesWhatItCannotBeSureOf(t *testing.T) {
	b, _ := json.Marshal(Default())
	good := string(b)
	for name, change := range map[string][2]string{
		"missing led":     {`"led":true,`, ``},
		"missing enabled": {`"enabled":true,`, ``},
		"misspelt":        {`"isolated"`, `"isolate"`},
		"VLAN 0":          {`"mode":"trunk"`, `"mode":"trunk","vlan":0`},
		"text VLAN":       {`"mode":"trunk"`, `"mode":"access","vlan":"20"`},
	} {
		bad := strings.Replace(good, change[0], change[1], 1)
		if bad == good {
			t.Fatalf("%s: the test changed nothing", name)
		}
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, bad := range []string{"", "{}", "null", good + good, good[:40]} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%.20q was accepted", bad)
		}
	}
}

func TestFile(t *testing.T) {
	dir := t.TempDir()
	f := NewFile(dir)
	if c, err := f.Load(mac); c != nil || err != nil {
		t.Fatalf("none yet: %v, %v", c, err)
	}
	want := Default()
	want.Ports[2] = Port{Port: 3, Name: "FOH", Mode: Access, VLAN: 20, Enabled: true, Isolated: true}
	want.Mirror = &Mirror{Source: 5, Dest: 4}
	if err := f.Save(mac, want); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Load(mac); err != nil || !got.Equal(want) {
		t.Errorf("got %+v, %v", got, err)
	}
	path := filepath.Join(dir, "desired", "00005e005310.json")
	os.WriteFile(path, []byte(`{"led":true}`), 0o600)
	if _, err := f.Load(mac); err == nil {
		t.Error("a bad hand edit was accepted")
	}
	for range 2 {
		if err := f.Delete(mac); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is still there")
	}
}
