package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"unifi-unplugged/daemon/internal/app"
	"unifi-unplugged/daemon/internal/control"
	"unifi-unplugged/daemon/internal/controller"
	"unifi-unplugged/daemon/internal/flexminitest"
	"unifi-unplugged/daemon/internal/hosttools"
)

// These tests cover what the package puts on the router around the daemon.

const packageDir = "../../../openwrt/daemon"

// TestMain lets the test program stand in for the real one, so that a test can
// freeze or kill a daemon without freezing itself.
func TestMain(m *testing.M) {
	if os.Getenv("UNPLUGGED_AS_PROGRAM") != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

func buildNames(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../../../openwrt/name")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for l := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && !strings.HasPrefix(l, "#") {
			out[k] = v
		}
	}
	return out
}

func TestNamesMatchTheBuild(t *testing.T) {
	n := buildNames(t)
	if n["NAME"] != app.Name || n["ID"] != app.ID {
		t.Errorf("openwrt/name has %v, the program has %s and %s", n, app.Name, app.ID)
	}
}

// packaged returns one of the package's files as it will be on the router.
func packaged(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(packageDir, "files", file))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("@NAME@", app.Name, "@ID@", app.ID).Replace(string(b))
}

func put(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestScriptsParse(t *testing.T) {
	hosttools.Bin(t)
	files, _ := filepath.Glob(filepath.Join(packageDir, "files", "*"))
	checked := 0
	for _, f := range files {
		text := packaged(t, filepath.Base(f))
		if !strings.HasPrefix(text, "#!/bin/sh") {
			continue
		}
		checked++
		p := filepath.Join(t.TempDir(), "s")
		put(t, p, text, 0o755)
		for _, sh := range [][]string{{"sh", "-n", p}, {"busybox", "ash", "-n", p}} {
			if out, err := exec.Command(sh[0], sh[1:]...).CombinedOutput(); err != nil {
				t.Errorf("%s: %v %s", f, err, out)
			}
		}
	}
	if checked != 4 {
		t.Errorf("checked %d scripts, want 4", checked)
	}
}

// ---- the service script ----

// miniRouter is a folder tree with OpenWrt's own shell libraries, uci and
// procd.sh. Only the programs around them are stand-ins.
type miniRouter struct {
	t    *testing.T
	root string
}

func newMiniRouter(t *testing.T, release string) *miniRouter {
	r := &miniRouter{t, t.TempDir()}
	if err := os.CopyFS(r.root, os.DirFS(hosttools.Root(t, release))); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(hosttools.Busybox())
	if err != nil {
		t.Fatal(err)
	}
	r.put("bin/busybox", string(b), 0o755)
	list, err := exec.Command(hosttools.Busybox(), "--list").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range strings.Fields(string(list)) {
		os.Symlink("/bin/busybox", filepath.Join(r.root, "bin", a))
	}
	for p, s := range map[string]string{
		"dev/null": "", "var/lock/x": "", "tmp/x": "", "fake/log": "", "fake/netstat": "",
		"etc/init.d/" + app.Name:               packaged(t, "init"),
		"etc/config/" + app.ID:                 packaged(t, "config"),
		"usr/lib/" + app.Name + "/watchdog.sh": packaged(t, "watchdog.sh"),
		"etc/init.d/uhttpd":                    "#!/bin/sh\nexit 0\n",
		"usr/sbin/" + app.Name:                 "#!/bin/sh\necho \"program $*\" >>/fake/log\n",
		"usr/sbin/flock":                       "#!/bin/sh\nexit 0\n",
		"usr/sbin/nft":                         "#!/bin/sh\necho \"nft $*\" >>/fake/log\n",
		"usr/sbin/netstat":                     "#!/bin/sh\ncat /fake/netstat\n",
		"usr/sbin/logger":                      "#!/bin/sh\necho \"logger $*\" >>/fake/log\n",
		"usr/sbin/ubus": `#!/bin/sh
case "$2 $3" in
	"network.interface dump") cat /fake/network ;;
	"service set") printf %s "$4" >/fake/set ;;
	*) echo "ubus $*" >>/fake/log ;;
esac
`,
	} {
		r.put(p, s, 0o755)
	}
	r.lan("192.0.2.1")
	return r
}

func (r *miniRouter) put(p, s string, mode os.FileMode) {
	r.t.Helper()
	put(r.t, filepath.Join(r.root, p), s, mode)
}

func (r *miniRouter) read(p string) string {
	b, _ := os.ReadFile(filepath.Join(r.root, p))
	return string(b)
}

func (r *miniRouter) lan(ip string) {
	addr := ""
	if ip != "" {
		addr = `{"address":"` + ip + `","mask":24}`
	}
	r.put("fake/network", `{"interface":[{"interface":"wan","up":true,"l3_device":"wan","ipv4-address":[{"address":"198.51.100.7","mask":24}]},
		{"interface":"lan","up":true,"l3_device":"br-lan","device":"br-lan","ipv4-address":[`+addr+`]}]}`, 0o644)
}

// holds makes a program appear to have a port.
func (r *miniRouter) holds(addr, pid, program string) {
	r.put("fake/netstat", r.read("fake/netstat")+
		fmt.Sprintf("tcp        0      0 %s            0.0.0.0:*               LISTEN      %s/x -a http://127.0\n", addr, pid), 0o644)
	os.MkdirAll(filepath.Join(r.root, "proc", pid), 0o755)
	os.Symlink(program, filepath.Join(r.root, "proc", pid, "exe"))
}

type procdMessage struct {
	Name      string `json:"name"`
	Instances map[string]struct {
		Command []string `json:"command"`
		Respawn []string `json:"respawn"`
		File    []string `json:"file"` // procd restarts it if one of these changes
		Stdout  bool     `json:"stdout"`
		Stderr  bool     `json:"stderr"`
	} `json:"instances"`
	Triggers json.RawMessage `json:"triggers"`
}

// service runs the script and returns what it told procd, and what else it did.
func (r *miniRouter) service(action string) (m procdMessage, log string) {
	r.t.Helper()
	r.put("fake/set", "", 0o644)
	r.put("fake/log", "", 0o644)
	c := exec.Command("unshare", "-rm", "sh", "-c", `mount --bind /dev/null "$0/dev/null" && exec chroot "$0" /etc/init.d/"$1" "$2"`, r.root, app.Name, action)
	c.Env = []string{"PATH=" + os.Getenv("PATH") + ":/sbin:/usr/sbin:/bin:/usr/bin"}
	out, err := c.CombinedOutput()
	if err != nil || len(out) > 0 {
		r.t.Errorf("%s: %v %s", action, err, out)
	}
	if s := r.read("fake/set"); s != "" {
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			r.t.Fatalf("%v in %s", err, s)
		}
	}
	return m, r.read("fake/log")
}

func (r *miniRouter) set(settings ...string) {
	r.t.Helper()
	for _, s := range settings {
		if out, err := exec.Command("uci", "-c", filepath.Join(r.root, "etc/config"), "set", s).CombinedOutput(); err != nil {
			r.t.Fatalf("%v %s", err, out)
		}
	}
	for _, p := range []string{app.ID, "uhttpd"} {
		exec.Command("uci", "-c", filepath.Join(r.root, "etc/config"), "commit", p).Run()
	}
}

func TestService(t *testing.T) {
	const (
		gl    = " -luci http://127.0.0.1:8080"
		start = "/usr/sbin/unifi-unplugged daemon -syslog -wait 10s -log-level info -listen 192.0.2.1:%s -inform-url http://unifi:8080/inform -interface lan"
		dog   = "/bin/sh /usr/lib/unifi-unplugged/watchdog.sh 192.0.2.1 8080 %s br-lan"
	)
	want := func(t *testing.T, m procdMessage, port, extra string) {
		t.Helper()
		d, w := m.Instances["daemon"], m.Instances["watchdog"]
		if got, want := strings.Join(d.Command, " "), fmt.Sprintf(start, port)+extra; got != want {
			t.Errorf("daemon:\n got %s\nwant %s", got, want)
		}
		if got, want := strings.Join(w.Command, " "), fmt.Sprintf(dog, port); got != want {
			t.Errorf("watchdog:\n got %s\nwant %s", got, want)
		}
		if !slices.Equal(d.Respawn, []string{"3600", "5", "0"}) || !slices.Equal(w.Respawn, d.Respawn) || !d.Stdout || !d.Stderr {
			t.Errorf("%+v", m.Instances)
		}
		if !slices.Equal(d.File, d.Command[:1]) || !slices.Equal(w.File, w.Command[1:2]) {
			t.Errorf("an upgrade would not restart them: %v, %v", d.File, w.File)
		}
	}
	for _, release := range hosttools.Releases {
		fresh := func(name string, do func(t *testing.T, r *miniRouter)) {
			t.Run(release+" "+name, func(t *testing.T) {
				hosttools.UCI(t, release)
				do(t, newMiniRouter(t, release))
			})
		}
		const hosts = "tmp/hosts/unifi-unplugged"
		signal := `ubus call service signal { "name": "dnsmasq" }`

		fresh("8080 is free", func(t *testing.T, r *miniRouter) {
			r.holds("0.0.0.0:80", "50", "/usr/sbin/uhttpd")
			r.holds("0.0.0.0:18080", "51", "/usr/sbin/other") // ends the same way
			m, log := r.service("start")
			want(t, m, "8080", "")
			if m.Name != app.Name || !strings.Contains(log, signal) {
				t.Errorf("name %q, log %s", m.Name, log)
			}
			if got := r.read(hosts); got != "192.0.2.1 unifi\n" {
				t.Errorf("hosts: %q", got)
			}
			for _, s := range []string{`"interface","lan"`, `"package","unplugged"`, `"package","uhttpd"`, `"/etc/init.d/unifi-unplugged","reload"`} {
				var c bytes.Buffer
				json.Compact(&c, m.Triggers)
				if !strings.Contains(strings.ReplaceAll(c.String(), `\/`, "/"), s) {
					t.Errorf("no trigger with %s in %s", s, &c)
				}
			}

			// Our own daemon has the port now, which changes nothing.
			r.holds("192.0.2.1:8080", "60", "/usr/sbin/unifi-unplugged")
			m, log = r.service("reload")
			want(t, m, "8080", "")
			if !strings.Contains(log, "program reload") || strings.Contains(log, "dnsmasq") {
				t.Errorf("reload: %s", log)
			}

			r.lan("192.0.2.77")
			m, _ = r.service("reload")
			if c := strings.Join(m.Instances["daemon"].Command, " "); !strings.Contains(c, "-listen 192.0.2.77:8080") || r.read(hosts) != "192.0.2.77 unifi\n" {
				t.Errorf("after the address changed: %s, %s", c, r.read(hosts))
			}

			_, log = r.service("stop")
			if !strings.Contains(log, "nft delete table ip unplugged") || !strings.Contains(log, signal) || r.read(hosts) != "" {
				t.Errorf("stop: %s", log)
			}
		})
		fresh("plain OpenWrt with our page for GL", func(t *testing.T, r *miniRouter) {
			r.put("usr/lib/oui-httpd/rpc/"+app.Name, "", 0o644) // the .ipk brings it everywhere
			m, _ := r.service("start")
			want(t, m, "8080", "")
		})
		fresh("LuCI has 8080", func(t *testing.T, r *miniRouter) {
			r.holds("0.0.0.0:8080", "50", "/usr/sbin/uhttpd")
			m, _ := r.service("start")
			want(t, m, "8088", gl)
			r.holds("192.0.2.1:8088", "60", "/usr/sbin/unifi-unplugged (deleted)") // during an upgrade
			m, _ = r.service("reload")
			want(t, m, "8088", gl)
		})
		fresh("LuCI will have 8080", func(t *testing.T, r *miniRouter) {
			r.put("etc/config/uhttpd", "config uhttpd main\n\tlist listen_http '0.0.0.0:8080'\n\tlist listen_http '[::]:8080'\n", 0o644)
			r.holds("0.0.0.0:8088", "51", "/usr/sbin/other")
			m, _ := r.service("start")
			want(t, m, "8089", gl)
		})
		fresh("GL firmware without LuCI yet", func(t *testing.T, r *miniRouter) {
			r.put("etc/glversion", "4.11.2\n", 0o644)
			m, _ := r.service("start")
			want(t, m, "8088", gl)
			r.holds("0.0.0.0:8080", "50", "/usr/sbin/uhttpd") // someone opened it
			m, _ = r.service("reload")
			want(t, m, "8088", gl)
		})
		fresh("nothing to start", func(t *testing.T, r *miniRouter) {
			r.lan("")
			m, log := r.service("start")
			if len(m.Instances) != 0 || len(m.Triggers) < 20 || !strings.Contains(log, "waiting for the network 'lan'") {
				t.Errorf("no address: %+v\n%s", m, log)
			}
			r.lan("192.0.2.1")
			r.service("start")
			r.set(app.ID + ".main.enabled=0")
			if m, _ = r.service("reload"); len(m.Instances) != 0 || len(m.Triggers) < 20 || r.read(hosts) != "" {
				t.Errorf("turned off: %+v, hosts %q", m, r.read(hosts))
			}
			r.set(app.ID+".main.enabled=1", app.ID+".main.inform_host=x y")
			if m, log = r.service("start"); len(m.Instances) != 0 || !strings.Contains(log, "is not a name") || r.read(hosts) != "" {
				t.Errorf("bad name: %+v\n%s", m, log)
			}
			r.set(app.ID+".main.inform_host=192.0.2.1", app.ID+".main.log_level=debug", app.ID+".main.uplink_device=lan2")
			m, _ = r.service("start")
			if c := strings.Join(m.Instances["daemon"].Command, " "); !strings.Contains(c, "http://192.0.2.1:8080/inform") || !strings.Contains(c, "-log-level debug") || !strings.Contains(c, "-uplink-device lan2") || r.read(hosts) != "" {
				t.Errorf("an address as the name: %s, hosts %q", c, r.read(hosts))
			}
		})
	}
}

// ---- the watchdog ----

// inNamespace runs the rest of a test as root of a private network. It returns
// true in the copy that should do the work.
func inNamespace(t *testing.T) bool {
	if os.Getenv("UNPLUGGED_NS") != "" {
		return true
	}
	c := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	c.Env = append(os.Environ(), "UNPLUGGED_NS=1")
	c.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
	}
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return false
}

func command(t *testing.T, line string) string {
	t.Helper()
	f := strings.Fields(line)
	out, err := exec.Command(f[0], f[1:]...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v %s", line, err, out)
	}
	return string(out)
}

func startProgram(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	c := exec.Command(os.Args[0], args...)
	c.Env = append(os.Environ(), "UNPLUGGED_AS_PROGRAM=1")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	return c
}

// A LuCI, a daemon, the real watchdog and real nftables. A client on the LAN
// asks port 8080 and sees who answers.
func TestWatchdog(t *testing.T) {
	hosttools.Bin(t)
	if !inNamespace(t) {
		return
	}
	// The client is a second network at the end of a virtual cable.
	client := exec.Command("unshare", "-n", "sleep", "60")
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	defer client.Process.Kill()
	pid := strconv.Itoa(client.Process.Pid)
	own, _ := os.Readlink("/proc/self/ns/net")
	for {
		if ns, _ := os.Readlink("/proc/" + pid + "/ns/net"); ns != "" && ns != own {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	in := "nsenter --net=/proc/" + pid + "/ns/net "
	for _, l := range []string{
		"ip link set lo up", "ip link add br-lan type veth peer name far", "ip link set far netns " + pid,
		"ip addr add 192.0.2.1/24 dev br-lan", "ip addr add 192.0.2.9/24 dev br-lan", "ip link set br-lan up",
		in + "ip addr add 192.0.2.2/24 dev far", in + "ip link set far up",
	} {
		command(t, l)
	}

	l, err := net.Listen("tcp4", "0.0.0.0:8080")
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "LuCI "+r.URL.Path) }))

	dir := t.TempDir()
	daemon := func() *exec.Cmd {
		return startProgram(t, "daemon", "-listen", "192.0.2.1:8088", "-luci", "http://127.0.0.1:8080", "-state-dir", dir,
			"-config-dir", dir, "-socket", filepath.Join(dir, "sock"), "-leases", "", "-wait", "5s")
	}
	log := filepath.Join(dir, "log")
	put(t, filepath.Join(dir, "bin/logger"), "#!/bin/sh\necho \"$*\" >>"+log+"\n", 0o755)
	put(t, filepath.Join(dir, "bin/ubus"), "#!/bin/sh\necho \"ubus $*\" >>"+log+"\nkill -9 $(cat "+dir+"/pid)\n", 0o755)
	put(t, filepath.Join(dir, "watchdog.sh"), packaged(t, "watchdog.sh"), 0o755)
	logged := func() string { b, _ := os.ReadFile(log); return string(b) }

	ask := func(addr string) string {
		out, _ := exec.Command("sh", "-c", in+"uclient-fetch -q -T 1 -O - http://"+addr+app.HealthPath()).Output()
		return strings.TrimSpace(string(out))
	}
	answers := func(when, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if got = ask("192.0.2.1:8080"); strings.HasPrefix(got, want) {
				return
			}
		}
		t.Fatalf("%s: got %q, want %q\n%s", when, got, want, logged())
	}

	answers("before anything runs", "LuCI")
	d := daemon()
	put(t, filepath.Join(dir, "pid"), strconv.Itoa(d.Process.Pid), 0o644)
	w := exec.Command("busybox", "ash", filepath.Join(dir, "watchdog.sh"), "192.0.2.1", "8080", "8088", "br-lan")
	w.Env = append(os.Environ(), "PATH="+dir+"/bin:"+os.Getenv("PATH"), "WATCHDOG_EVERY=0.2", "WATCHDOG_TIMEOUT=1", "WATCHDOG_RESTART=3")
	var werr bytes.Buffer
	w.Stderr = &werr
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Process.Kill()
	answers("running", "ok")
	if out := command(t, in+"uclient-fetch -q -T 2 -O - http://192.0.2.1:8080/cgi-bin/luci/"); out != "LuCI /cgi-bin/luci/" {
		t.Errorf("LuCI through the daemon: %q", out)
	}
	if got := ask("192.0.2.9:8080"); !strings.HasPrefix(got, "LuCI") {
		t.Errorf("traffic for another address was taken too: %q", got)
	}

	command(t, "nft flush ruleset")
	answers("after every firewall rule was cleared", "ok")

	d.Process.Kill()
	d.Wait()
	answers("killed", "LuCI")
	if strings.Contains(logged(), "ubus") {
		t.Error("a daemon that was only gone for a moment was restarted")
	}
	d = daemon()
	put(t, filepath.Join(dir, "pid"), strconv.Itoa(d.Process.Pid), 0o644)
	answers("back", "ok")

	d.Process.Signal(syscall.SIGSTOP)
	answers("frozen", "LuCI")
	d.Wait() // until the watchdog has it killed
	if !strings.Contains(logged(), `ubus call service signal {"name":"unifi-unplugged","instance":"daemon","signal":9}`) {
		t.Errorf("not restarted through procd:\n%s", logged())
	}
	daemon()
	answers("back again", "ok")

	w.Process.Signal(syscall.SIGTERM)
	w.Wait()
	if out := command(t, "nft list tables"); out != "" {
		t.Errorf("left after a stop: %s", out)
	}
	answers("stopped", "LuCI")
	if werr.Len() > 0 {
		t.Errorf("the watchdog complained: %s", &werr)
	}
}

// ---- keeping a copy of the package ----

func TestKeepPackage(t *testing.T) {
	hosttools.Bin(t)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "keep.sh"), packaged(t, "keep-package.sh"), 0o755)
	ipk := func(name, pkg string) string {
		b := t.TempDir()
		put(t, b+"/control", "Package: "+pkg+"\nVersion: 1\n", 0o644)
		command(t, "tar -C "+b+" -czf "+b+"/control.tar.gz ./control")
		command(t, "tar -C "+b+" -czf "+filepath.Join(dir, name)+" ./control.tar.gz")
		return filepath.Join(dir, name)
	}
	ours, other := ipk("upload.ipk", app.Name), ipk("other.ipk", "luci-app-"+app.Name)
	// A stand-in for opkg: it runs the script from a shell of its own.
	want := app.Name
	install := func(args ...string) string {
		c := exec.Command("busybox", append([]string{"ash", "-c", `busybox ash -c "busybox ash ` + dir + `/keep.sh ` + dir + `/etc/pkg ` + want + `; true"; true`, "opkg", "install"}, args...)...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return string(out)
	}
	kept := filepath.Join(dir, "etc/pkg", app.Name+".ipk")
	if out := install(other); !strings.Contains(out, "did not come from a file") {
		t.Error(out)
	}
	if _, err := os.Stat(kept); err == nil {
		t.Error("kept somebody else's package")
	}
	for _, a := range []string{ours, "upload.ipk", kept} { // the last is a reinstall from the copy
		out := install(other, a)
		got, _ := os.ReadFile(kept)
		want, _ := os.ReadFile(ours)
		if !strings.Contains(out, "A copy") || !bytes.Equal(got, want) {
			t.Errorf("%s: %s", a, out)
		}
	}
	if e, _ := os.ReadDir(filepath.Dir(kept)); len(e) != 1 {
		t.Errorf("%v", e)
	}
	// The web pages, installed in the same command.
	want = "luci-app-" + app.Name
	if out := install(ours, other); !strings.Contains(out, "A copy") {
		t.Error(out)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "etc/pkg", want+".ipk"))
	if b, _ := os.ReadFile(other); !bytes.Equal(got, b) {
		t.Error("kept the wrong file")
	}
}

// ---- rpcd ----

func (r *rig) rpc(method, args string) map[string]any {
	r.t.Helper()
	var out bytes.Buffer
	if err := rpc([]string{"call", method}, strings.NewReader(args), &out); err != nil {
		r.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		r.t.Fatalf("%s: %v in %s", method, err, &out)
	}
	return m
}

func TestAccessListMatchesTheMethods(t *testing.T) {
	var acl map[string]struct {
		Read, Write struct{ Ubus map[string][]string }
	}
	if err := json.Unmarshal([]byte(packaged(t, "acl.json")), &acl); err != nil {
		t.Fatal(err)
	}
	a := acl[app.Name]
	read, write := a.Read.Ubus[app.ID], a.Write.Ubus[app.ID]
	var have []string
	for m, x := range control.Methods {
		have = append(have, m)
		if slices.Contains(read, m) == x.Writes || slices.Contains(write, m) != x.Writes {
			t.Errorf("%s: writes is %v, read access has %v, write access has %v", m, x.Writes, read, write)
		}
	}
	if len(read)+len(write) != len(have) {
		t.Errorf("the list has %v and %v, the program has %v", read, write, have)
	}
	var out bytes.Buffer
	var list map[string]map[string]any
	if err := rpc([]string{"list"}, nil, &out); err != nil || json.Unmarshal(out.Bytes(), &list) != nil || len(list) != len(have) {
		t.Errorf("%v: %s", err, &out)
	}
	for m, args := range list {
		if args == nil {
			t.Errorf("%s: rpcd needs an object, even an empty one", m)
		}
	}
}

// The page has its own lists, one in each wrapper.
func TestPageListsMatchTheMethods(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../../luci/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	between := func(s, from, to string) string {
		_, s, ok := strings.Cut(s, from)
		s, _, end := strings.Cut(s, to)
		if !ok || !end {
			t.Fatalf("no list after %q", from)
		}
		return s
	}
	gl := map[string]bool{}
	for _, m := range regexp.MustCompile(`"(\w+)"`).FindAllStringSubmatch(between(read("files/gl-rpc.lua"), "local methods = {", "}"), -1) {
		gl[m[1]] = true
	}
	for m := range control.Methods {
		if !gl[m] {
			t.Errorf("GL's RPC file lacks %s", m)
		}
	}
	if len(gl) != len(control.Methods) {
		t.Errorf("GL's RPC file has %v", gl)
	}
	lists := regexp.MustCompile(`(\w+): \[([^\]]*)\]`).FindAllStringSubmatch(between(read("wrappers/luci.js"), "var METHODS = {", "};"), -1)
	if len(lists) < 15 {
		t.Errorf("only %d methods for LuCI", len(lists))
	}
	for _, l := range lists {
		m, ok := control.Methods[l[1]]
		if !ok {
			t.Errorf("there is no method %s", l[1])
		}
		for _, a := range regexp.MustCompile(`\w+`).FindAllString(l[2], -1) {
			if _, ok := m.Args[a]; !ok {
				t.Errorf("%s has no argument %s", l[1], a)
			}
		}
	}
}

// Everything rpcd can do, then a search for the key in all of it: replies, log,
// settings and snapshots.
func TestRPCAndNoKeyAnywhere(t *testing.T) {
	r := newRig(t)
	sock := filepath.Join(r.dir, "sock")
	was := rpcSocket
	rpcSocket = sock
	t.Cleanup(func() { rpcSocket = was })
	if m := r.rpc("status", ""); m["error"] == nil || m["down"] != true {
		t.Errorf("no daemon: %v", m)
	}

	image := flexminitest.PutFirmware(t, r.dir, "2.9.0.950", true)
	var log bytes.Buffer
	c := exec.Command(os.Args[0], "daemon", "-syslog", "-log-level", "debug", "-listen", r.addr, "-inform-url", r.url(),
		"-state-dir", r.dir, "-config-dir", r.dir, "-socket", sock, "-leases", "", "-clock-file", filepath.Join(r.dir, "clock"))
	c.Env = append(os.Environ(), "UNPLUGGED_AS_PROGRAM=1")
	var stderr bytes.Buffer
	c.Stdout, c.Stderr = &log, &stderr
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Process.Kill()
	var replies []string
	called := map[string]bool{}
	call := func(method, args string) map[string]any {
		called[method] = true
		m := r.rpc(method, args)
		b, _ := json.Marshal(m)
		replies = append(replies, string(b))
		return m
	}
	ok := func(method, args string) map[string]any {
		t.Helper()
		m := call(method, args)
		if m["error"] != nil {
			t.Fatalf("%s %s: %v", method, args, m)
		}
		return m
	}
	state := func() (s controller.State) {
		if l, _ := r.rpc("status", "")["switches"].([]any); len(l) == 1 {
			v, _ := l[0].(map[string]any)["state"].(string)
			s = controller.State(v)
		}
		return s
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("timed out: %s", what)
			}
		}
	}
	f := flexminitest.New(t, mac1)
	wait("daemon", func() bool { return r.rpc("status", "")["error"] == nil })
	unplug := r.plugIn(f)
	wait("waiting", func() bool { return state() == controller.Waiting })
	id := `"mac":"` + mac1 + `","ubus_rpc_session":"00000000"` // rpcd adds the session
	ok("adopt", "{"+id+"}")
	wait("in sync", func() bool { return state() == controller.InSync })
	for _, reset := range []string{"factory_reset", "reset_all", "forget_all"} {
		ok(reset, "{"+id+"}")
		wait(reset, func() bool { return state() == controller.Waiting })
		ok("adopt", "{"+id+"}")
		wait("in sync again", func() bool { return state() == controller.InSync })
	}
	if m := ok("switch", "{"+id+"}"); m["staged"] != nil || m["config"] == nil || m["vlans"] == nil {
		t.Errorf("switch: %v", m)
	}
	ok("stage", "{"+id+`,"edit":{"port":2,"name":"It's Café","mode":"access","vlan":20}}`)
	wait("apply", func() bool { return call("apply", "{"+id+"}")["error"] == nil })
	wait("the change", func() bool { return f.Port(2).PVID == 20 })
	if f.Port(2).Name != "It's Café" {
		t.Errorf("%+v", f.Port(2))
	}
	if m := ok("snapshots", "{"+id+"}"); len(m["snapshots"].([]any)) != 1 {
		t.Errorf("snapshots: %v", m)
	}
	wait("restore", func() bool { return call("restore", "{"+id+`,"seq":1}`)["error"] == nil })
	wait("apply the restore", func() bool { return call("apply", "{"+id+"}")["error"] == nil })
	wait("the restore", func() bool { return f.Port(2).PVID == 0 })
	ok("locate", "{"+id+`,"on":true}`)
	wait("locate", f.Locating)
	ok("rename", "{"+id+`,"name":"Rack"}`)
	wait("LED", func() bool { return call("led", "{"+id+`,"on":false}`)["error"] == nil })
	wait("the LED", func() bool { return strings.Contains(f.MgmtCfg, "led_enabled=false") })
	ok("reboot", "{"+id+"}")
	wait("reboot", func() bool { return f.Restarts == 1 })
	ok("snapshot_save", "{"+id+`,"name":"Show day"}`)
	if m := ok("firmware", ""); len(m["models"].([]any)) != 1 {
		t.Errorf("firmware: %v", m)
	}
	wait("the restart to be seen", func() bool { return !strings.Contains(fmt.Sprint(r.rpc("status", "")), "rebooting") })
	f.Uptime = 3600
	wait("upgrade", func() bool { return call("upgrade", "{"+id+`,"version":"2.9.0.950"}`)["error"] == nil })
	wait("the new version", func() bool { return strings.Contains(fmt.Sprint(r.rpc("status", "")), "firmware:2.9.0.950") })
	wait("the end of it", func() bool {
		return strings.Contains(fmt.Sprint(call("upgrade_all", "")["error"]), "no online switch has an update")
	})
	ok("firmware_delete", `{"model":"USMINI","version":"2.9.0.950"}`)
	for at := 0; at < len(image); at += 24000 {
		end := min(at+24000, len(image))
		ok("firmware_upload", fmt.Sprintf(`{"model":"USMINI","offset":%d,"data":%q,"last":%v}`, at, base64.RawURLEncoding.EncodeToString(image[at:end]), end == len(image)))
	}
	ok("snapshot_delete", "{"+id+`,"seq":3}`)
	ok("stage", "{"+id+`,"edit":{"port":3,"enabled":false}}`)
	ok("discard", "{"+id+"}")
	ok("set_log_level", `{"level":"debug"}`)
	ok("settings", "")
	if m := ok("vlans", ""); len(m["networks"].([]any)) != 3 {
		t.Errorf("vlans: %v", m)
	}
	// Setting the clock of this PC is not wanted, and not allowed either.
	if m := call("set_clock", `{"time":1}`); m["error"] == nil {
		t.Errorf("set_clock: %v", m)
	}
	for args, method := range map[string]string{"{" + id + `,"seq":99}`: "restore", "{" + id + `,"confirm":true}`: "revert", "{": "status",
		"{" + id + `,"edit":{"port":2,"vlam":20}}`: "stage", `{"mac":"x"}`: "adopt", `{}`: "switch", `{"level":"loud"}`: "set_log_level",
		`{"model":"USMINI","version":"1"}`: "firmware_get", `{"model":"USMINI","data":"!"}`: "firmware_upload", "[]": "firmware_check"} {
		if m := call(method, args); m["error"] == nil {
			t.Errorf("%s %s was accepted: %v", method, args, m)
		}
	}
	ok("status", "")
	for m := range control.Methods {
		if !called[m] && m != "forget" {
			t.Errorf("%s was never tried", m)
		}
	}

	key := f.Key()
	config, _ := os.ReadFile(filepath.Join(r.dir, app.ID))
	snap, _ := os.ReadFile(filepath.Join(r.dir, "snapshots/00005e005310/1.json"))
	ok("forget", "{"+id+"}")
	wait("forgotten", func() bool { return state() == controller.Waiting })
	unplug()
	c.Process.Signal(syscall.SIGTERM)
	if err := c.Wait(); err != nil {
		t.Error(err)
	}
	for what, text := range map[string]string{"the log": log.String(), "the settings": string(config), "a snapshot": string(snap), "a reply": strings.Join(replies, "\n")} {
		if len(text) < 100 {
			t.Errorf("%s is too short to have been checked: %q", what, text)
		}
		if strings.Contains(strings.ToLower(text), key) {
			t.Errorf("the key is in %s", what)
		}
	}
	if stderr.Len() > 0 || strings.Contains(log.String(), "time=") {
		t.Errorf("syslog gets odd lines: %s", &stderr)
	}
}

func TestOddLogLevelIsNotFatal(t *testing.T) {
	r := newRig(t)
	r.start("-log-level", "loud")
}

// A daemon started while the last one is still stopping waits its turn.
func TestWaitsForTheLastDaemon(t *testing.T) {
	r := newRig(t)
	r.start()
	c := startProgram(t, "daemon", "-wait", "5s", "-listen", r.addr, "-state-dir", r.dir, "-config-dir", r.dir, "-socket", filepath.Join(r.dir, "sock"), "-leases", "")
	time.Sleep(300 * time.Millisecond)
	if err := c.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("the second daemon gave up: %v", err)
	}
	r.stop()
	r.until("the second daemon to answer", func() bool { return portOwner(r.addr) })
}

// portOwner reports whether the inform port answers the health check.
func portOwner(addr string) bool {
	resp, err := http.Get("http://" + addr + app.HealthPath())
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b) == "ok\n"
}
