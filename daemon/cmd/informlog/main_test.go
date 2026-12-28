package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oddparts.dev/unifi-emu/inform"
)

const otherKey = "00112233445566778899aabbccddeeff"

// send posts body and returns the log text and the saved files by extension.
func send(t *testing.T, body []byte) (string, map[string][]byte) {
	t.Helper()
	dir := t.TempDir()
	var out bytes.Buffer
	r := &recorder{dir: dir, maxFiles: 10, log: log.New(&out, "", 0)}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/inform", bytes.NewReader(body)))
	if w.Code != http.StatusNotFound || w.Body.Len() != 0 {
		t.Fatalf("reply = %d with %d bytes, want an empty 404", w.Code, w.Body.Len())
	}
	files := map[string][]byte{}
	names, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Ext(n)] = b
	}
	return out.String(), files
}

func packet(t *testing.T, key, payload string, gcm bool) []byte {
	t.Helper()
	p := &inform.Packet{MAC: [6]byte{0, 0, 0x5e, 0, 0x53, 1}, Payload: []byte(payload)}
	enc := p.Encode
	if gcm {
		enc = p.EncodeGCM
	}
	b, err := enc(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodesDefaultKeyInform(t *testing.T) {
	for _, gcm := range []bool{false, true} {
		body := packet(t, inform.DefaultKey, `{"model":"USMINI"}`, gcm)
		out, files := send(t, body)
		if !bytes.Equal(files[".bin"], body) {
			t.Error("raw body was not saved unchanged")
		}
		if string(files[".json"]) != `{"model":"USMINI"}` {
			t.Errorf("saved JSON = %q", files[".json"])
		}
		if !strings.Contains(out, "mac=00:00:5e:00:53:01") || !strings.Contains(out, "USMINI") {
			t.Errorf("log is missing the MAC or payload:\n%s", out)
		}
	}
}

func TestUnknownKeyIsSavedButNotDecoded(t *testing.T) {
	out, files := send(t, packet(t, otherKey, `{"model":"USMINI"}`, true))
	if files[".bin"] == nil || files[".json"] != nil {
		t.Errorf("want only the raw body saved, got %d files", len(files))
	}
	if !strings.Contains(out, "default key did not decode") {
		t.Errorf("log does not say decoding failed:\n%s", out)
	}
}

func TestNonInformBodies(t *testing.T) {
	if out, files := send(t, nil); len(files) != 0 || !strings.Contains(out, "body=0 bytes") {
		t.Errorf("empty body: files=%d log=%s", len(files), out)
	}
	if out, _ := send(t, []byte("TNBU")); !strings.Contains(out, "not a TNBU packet") {
		t.Errorf("truncated packet not reported:\n%s", out)
	}
}

func TestKeysAreRedactedFromLog(t *testing.T) {
	out, _ := send(t, packet(t, inform.DefaultKey, `{"x_authkey":"`+otherKey+`","authkey":"`+inform.DefaultKey+`"}`, false))
	if strings.Contains(out, otherKey) {
		t.Error("a private key reached the log")
	}
	if !strings.Contains(out, inform.DefaultKey) {
		t.Error("the public default key should stay visible")
	}
}
