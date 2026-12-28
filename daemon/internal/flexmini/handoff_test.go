package flexmini

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"crypto/tls"
)

func TestHandoffSendsAdoptMessage(t *testing.T) {
	// httptest supplies a ready-made self-signed certificate.
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: s.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	got := make(chan []byte, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			got <- nil
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		b, _ := io.ReadAll(c)
		got <- b
		c.Write([]byte("ok"))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mac, _ := net.ParseMAC("00:00:5e:00:53:10")
	reply, err := handoff(ctx, "127.0.0.1", l.Addr().(*net.TCPAddr).Port, mac, "http://192.0.2.1:8080/inform")
	if err != nil {
		t.Fatal(err)
	}
	if string(reply) != "ok" {
		t.Errorf("reply = %q", reply)
	}

	var m map[string]any
	if err := json.Unmarshal(<-got, &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type": "adopt", "mac": "00:00:5e:00:53:10", "device_type": "usw", "ip": "127.0.0.1",
		"port": 22.0, "username": "ubnt", "password": "ubnt", "url": "http://192.0.2.1:8080/inform",
		"authkey": "ba86f2bbe107c7c57eb5f2690775c712", "key": nil,
	}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("message =\n%v\nwant\n%v", m, want)
	}
}

func TestHandoffReportsUnreachableSwitch(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if _, err := handoff(context.Background(), "127.0.0.1", port, nil, ""); err == nil {
		t.Error("want an error when nothing is listening")
	}
}
