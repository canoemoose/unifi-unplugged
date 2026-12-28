// Package flexmini holds what is specific to the USW-Flex-Mini.
package flexmini

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"oddparts.dev/unifi-emu/inform"
)

// HandoffPort is where a factory Flex Mini accepts the adopt message over TLS.
const HandoffPort = 22

// replyWait is how long to listen for an answer. None is documented, so
// silence is not an error.
const replyWait = 3 * time.Second

// adoptMessage is the Path B message (spec 6.2). The format comes from
// Flex Direct (MIT), src/controller-channel.mjs.
type adoptMessage struct {
	Type       string  `json:"type"`
	MAC        string  `json:"mac"`
	DeviceType string  `json:"device_type"`
	IP         string  `json:"ip"`
	Port       int     `json:"port"`
	Username   string  `json:"username"`
	Password   string  `json:"password"`
	URL        string  `json:"url"`
	AuthKey    string  `json:"authkey"`
	Key        *string `json:"key"`
}

// Handoff tells a factory Flex Mini which inform URL to use. It returns
// whatever the switch sent back, which may be nothing. Success only means the
// message was delivered: the proof is an inform arriving at informURL.
func Handoff(ctx context.Context, ip string, mac net.HardwareAddr, informURL string) ([]byte, error) {
	return handoff(ctx, ip, HandoffPort, mac, informURL)
}

func handoff(ctx context.Context, ip string, port int, mac net.HardwareAddr, informURL string) ([]byte, error) {
	msg, err := json.Marshal(adoptMessage{
		Type: "adopt", MAC: mac.String(), DeviceType: "usw", IP: ip, Port: HandoffPort,
		Username: "ubnt", Password: "ubnt", // public factory login
		URL: informURL, AuthKey: inform.DefaultKey,
	})
	if err != nil {
		return nil, err
	}

	// The switch's certificate is self-signed, so there is nothing to verify it against.
	d := tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer c.Close()

	if err := c.SetDeadline(time.Now().Add(replyWait)); err != nil {
		return nil, err
	}
	if _, err := c.Write(msg); err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}
	if err := c.(*tls.Conn).CloseWrite(); err != nil {
		return nil, fmt.Errorf("finish sending: %w", err)
	}
	// A timeout or reset here is expected: the message has already gone.
	reply, _ := io.ReadAll(io.LimitReader(c, 4096))
	return reply, nil
}
