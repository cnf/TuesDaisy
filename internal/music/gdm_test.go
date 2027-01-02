package music

import (
	"net"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

const answer = "HTTP/1.0 200 OK\r\nContent-Type: plex/media-player\r\nName: Den: left\r\nPort: 32500\r\nResource-Identifier: amp\r\n\r\n"

func TestBroadcast(t *testing.T) {
	for network, want := range map[string]string{"192.168.1.10/24": "192.168.1.255", "10.1.2.3/23": "10.1.3.255", "172.16.5.4/20": "172.16.15.255"} {
		ip, n, err := net.ParseCIDR(network)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		if got := broadcast(n); got.String() != want {
			t.Error(network, got)
		}
	}
}

func TestSearch(t *testing.T) {
	here := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}
	player, err := net.ListenUDP("udp4", here)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = player.Close() }()
	go func() {
		buf := make([]byte, 100)
		if _, from, err := player.ReadFromUDP(buf); err == nil {
			for _, text := range []string{"nonsense", strings.Replace(answer, "media-player", "media-server", 1), answer} {
				_, _ = player.WriteToUDP([]byte(text), from)
			}
		}
	}()
	conn, err := net.ListenUDP("udp4", here)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	got := search(conn, []*net.UDPAddr{player.LocalAddr().(*net.UDPAddr)}, 300*time.Millisecond)
	if len(got) != 1 || got[0].ID != "amp" || got[0].Name != "Den: left" || !slices.Equal(got[0].heard, []string{"http://127.0.0.1:32500"}) {
		t.Errorf("%+v", got)
	}
}

// A player that plex.tv does not know can be used, but gets no token.
func TestHeardPlayer(t *testing.T) {
	for _, way := range []string{"broadcast", "server"} {
		f, c := startPlex(t)
		tv := f.address
		f.address = "http://8.8.8.8:1" // what plex.tv says of all players
		if way == "broadcast" {
			c.hear = func() []plexPlayer { return []plexPlayer{{ID: "amp", Name: "Den", Present: true, heard: []string{tv}}} }
		} else {
			u, err := url.Parse(tv)
			if err != nil {
				t.Fatal(err)
			}
			f.clients = `{"MediaContainer":{"Server":[{"name":"Den","host":"` + u.Hostname() + `","port":"` + u.Port() + `","machineIdentifier":"amp"}]}}`
		}
		if err := c.Play(t.Context(), "plex:amp", "plex-server://track/3", ""); err != nil {
			t.Fatal(way, err)
		}
		if last := f.asked[len(f.asked)-1]; !strings.HasPrefix(last, "playMedia ") || strings.Contains(last, "token=") {
			t.Error(way, last)
		}
		if all, err := c.Players(t.Context()); err != nil || len(all) != 3 {
			t.Error(way, all, err)
		}
	}
}
