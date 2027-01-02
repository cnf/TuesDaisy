package music

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Players of Plex answer a broadcast on their network, which Plex calls GDM. This
// is after github.com/cnf/go-gdm.
const (
	gdmPort  = 32412
	gdmWait  = time.Second
	maxHeard = 50
)

// heardPlayers asks all networks that this machine is on.
func heardPlayers() []plexPlayer {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()
	var to []*net.UDPAddr
	faces, _ := net.Interfaces()
	for _, face := range faces {
		if face.Flags&net.FlagUp == 0 || face.Flags&net.FlagBroadcast == 0 {
			continue
		}
		all, _ := face.Addrs()
		for _, one := range all {
			if n, ok := one.(*net.IPNet); ok {
				if ip := broadcast(n); ip != nil {
					to = append(to, &net.UDPAddr{IP: ip, Port: gdmPort})
				}
			}
		}
	}
	return search(conn, to, gdmWait)
}

// broadcast is the address that reaches all of an IPv4 network.
func broadcast(n *net.IPNet) net.IP {
	ip := n.IP.To4()
	if ip == nil || len(n.Mask) != net.IPv4len {
		return nil
	}
	out := make(net.IP, net.IPv4len)
	for i := range out {
		out[i] = ip[i] | ^n.Mask[i]
	}
	return out
}

func search(conn *net.UDPConn, to []*net.UDPAddr, wait time.Duration) (out []plexPlayer) {
	for _, one := range to {
		_, _ = conn.WriteToUDP([]byte("M-SEARCH * HTTP/1.1\r\n\r\n"), one)
	}
	if conn.SetReadDeadline(time.Now().Add(wait)) != nil {
		return nil
	}
	buf := make([]byte, 2048)
	for len(out) < maxHeard {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		if p, ok := heardPlayer(string(buf[:n]), from.IP.String()); ok {
			out = append(out, p)
		}
	}
	return out
}

// heardPlayer reads an answer. The address is where it came from, whatever it says.
func heardPlayer(text, host string) (plexPlayer, bool) {
	first, rest, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, "HTTP/1.") || !strings.Contains(first, " 200 ") {
		return plexPlayer{}, false
	}
	says := map[string]string{}
	for line := range strings.Lines(rest) {
		if name, value, ok := strings.Cut(line, ":"); ok {
			says[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(value)
		}
	}
	p := plexPlayer{ID: says["resource-identifier"], Name: says["name"], Present: true, heard: []string{"http://" + net.JoinHostPort(host, says["port"])}}
	return p, p.ID != "" && says["port"] != "" && says["content-type"] == "plex/media-player"
}

// clients are the players that the server itself has heard.
func (c *Plex) clients(ctx context.Context) (out []plexPlayer) {
	var got struct {
		MediaContainer struct {
			Server []struct {
				ID   string          `json:"machineIdentifier"`
				Name string          `json:"name"`
				Host string          `json:"host"`
				Port json.RawMessage `json:"port"` // a number or a text
			}
		}
	}
	if c.ask(ctx, http.MethodGet, c.server+"/clients", nil, &got) != nil {
		return nil
	}
	for _, p := range got.MediaContainer.Server {
		if port := strings.Trim(string(p.Port), `"`); p.ID != "" && p.Host != "" && port != "" && port != "null" {
			out = append(out, plexPlayer{ID: p.ID, Name: p.Name, Present: true, heard: []string{"http://" + net.JoinHostPort(p.Host, port)}})
		}
	}
	return out
}

// withHeard adds players that were heard to those of the account.
func withHeard(listed, heard []plexPlayer) []plexPlayer {
	out := slices.Clone(listed)
	for _, p := range heard {
		i := slices.IndexFunc(out, func(o plexPlayer) bool { return o.ID == p.ID })
		if i < 0 {
			out = append(out, p)
			continue
		}
		out[i].Present = true
		out[i].heard = append(slices.Clone(out[i].heard), p.heard...)
	}
	return out
}
