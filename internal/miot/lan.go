package miot

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"time"
)

const (
	lanProbePort = 54321
	lanProbeLen  = 32
)

type LANDeviceInfo struct {
	DID string `json:"did"`
	IP  string `json:"ip"`
}

func ScanLAN(ctx context.Context) (map[string]LANDeviceInfo, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	probe, err := buildLANProbe()
	if err != nil {
		return nil, err
	}
	targets := lanBroadcastTargets()
	for _, addr := range targets {
		_, _ = conn.WriteToUDP(probe, addr)
	}

	results := map[string]LANDeviceInfo{}
	buf := make([]byte, 2048)
	for {
		deadline := time.Now().Add(200 * time.Millisecond)
		if err := conn.SetReadDeadline(deadline); err != nil {
			return nil, err
		}
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				select {
				case <-ctx.Done():
					return results, nil
				default:
					continue
				}
			}
			return nil, err
		}
		if n < lanProbeLen || addr == nil {
			continue
		}
		if did, ok := parseLANProbeResponse(buf[:n]); ok {
			results[did] = LANDeviceInfo{
				DID: did,
				IP:  addr.IP.String(),
			}
		}
	}
}

func buildLANProbe() ([]byte, error) {
	probe := make([]byte, lanProbeLen)
	copy(probe[:20], []byte("!1\x00 \xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xffMDID"))
	now := uint64(time.Now().UnixNano())
	binary.BigEndian.PutUint64(probe[20:28], now)
	return probe, nil
}

func parseLANProbeResponse(data []byte) (string, bool) {
	if len(data) < 16 {
		return "", false
	}
	if data[0] != 0x21 || data[1] != 0x31 {
		return "", false
	}
	did := binary.BigEndian.Uint64(data[4:12])
	if did == 0 {
		return "", false
	}
	return fmt.Sprintf("%d", did), true
}

func lanBroadcastTargets() []*net.UDPAddr {
	targets := []*net.UDPAddr{
		{IP: net.IPv4bcast, Port: lanProbePort},
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return targets
	}
	seen := map[string]bool{
		net.IPv4bcast.String(): true,
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP == nil || ipnet.IP.To4() == nil || ipnet.Mask == nil {
				continue
			}
			bcast := make(net.IP, len(ipnet.IP.To4()))
			ip4 := ipnet.IP.To4()
			for i := 0; i < 4; i++ {
				bcast[i] = ip4[i] | ^ipnet.Mask[i]
			}
			key := bcast.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, &net.UDPAddr{IP: bcast, Port: lanProbePort})
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		return targets[i].IP.String() < targets[j].IP.String()
	})
	return targets
}
