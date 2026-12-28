package luciproxy

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T, luci http.HandlerFunc) (front, back *httptest.Server) {
	t.Helper()
	back = httptest.NewServer(luci)
	t.Cleanup(back.Close)
	inform := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "inform") })
	h, err := Handler(inform, back.URL, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	front = httptest.NewUnstartedServer(h)
	front.Config.ReadTimeout, front.Config.WriteTimeout = 100*time.Millisecond, 100*time.Millisecond
	front.Start()
	t.Cleanup(front.Close)
	return front, back
}

func body(t *testing.T, r *http.Response, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPassThrough(t *testing.T) {
	front, _ := setup(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		http.SetCookie(w, &http.Cookie{Name: "sysauth_http", Value: "x", Path: "/cgi-bin/luci/"})
		w.Header().Set("X-LuCI-Login-Required", "yes")
		w.WriteHeader(http.StatusForbidden) // LuCI's login page is a 403
		io.WriteString(w, strings.Join([]string{r.Method, r.Host, r.URL.String(), r.Header.Get("Cookie"), string(b)}, "|"))
	})
	q, _ := http.NewRequest("POST", front.URL+"/ubus/?a=1%2F2", strings.NewReader(`{"id":1}`))
	q.Header.Set("Cookie", "sysauth_http=old")
	r, err := http.DefaultClient.Do(q)
	want := "POST|" + strings.TrimPrefix(front.URL, "http://") + `|/ubus/?a=1%2F2|sysauth_http=old|{"id":1}`
	if got := body(t, r, err); got != want {
		t.Errorf("LuCI saw %q\nwant %q", got, want)
	}
	if r.StatusCode != 403 || r.Header.Get("X-LuCI-Login-Required") != "yes" || len(r.Cookies()) != 1 {
		t.Errorf("the answer was changed: %d %v", r.StatusCode, r.Header)
	}
}

func TestInformNeverReachesLuCI(t *testing.T) {
	front, _ := setup(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("LuCI was sent %s", r.URL) })
	r, err := http.Post(front.URL+"/inform", "application/x-binary", strings.NewReader("TNBU"))
	if got := body(t, r, err); got != "inform" {
		t.Errorf("got %q", got)
	}
}

func TestRedirectsAreLeftToTheBrowser(t *testing.T) {
	front, _ := setup(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/cgi-bin/luci/", 302) })
	r, err := http.DefaultTransport.RoundTrip(httptest.NewRequest("GET", front.URL+"/", nil))
	body(t, r, err)
	if r.StatusCode != 302 || r.Header.Get("Location") != "/cgi-bin/luci/" {
		t.Errorf("%d to %q", r.StatusCode, r.Header.Get("Location"))
	}
}

// The front server here times out after 100 ms.
func TestSlowPagesAndUploads(t *testing.T) {
	front, _ := setup(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		time.Sleep(200 * time.Millisecond)
		w.Write(b)
	})
	pr, pw := io.Pipe()
	go func() {
		for range 3 {
			io.WriteString(pw, "part ")
			time.Sleep(80 * time.Millisecond)
		}
		pw.Close()
	}()
	r, err := http.Post(front.URL+"/cgi-bin/cgi-upload", "text/plain", pr)
	if got := body(t, r, err); got != "part part part " {
		t.Errorf("got %q", got)
	}
}

func TestLuCIDown(t *testing.T) {
	front, back := setup(t, nil)
	back.Close()
	r, err := http.Get(front.URL + "/cgi-bin/luci/")
	if got := body(t, r, err); r.StatusCode != http.StatusBadGateway || !strings.Contains(got, "not answering") {
		t.Errorf("%d %q", r.StatusCode, got)
	}
}
