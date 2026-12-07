package modules

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	bbotconfig "axiomnizam.bitbd.net/axiomnizam/internal/anont/bbot/config"
)

// caaRecord is a decoded DNS CAA answer.
type caaRecord struct {
	Flags uint8
	Tag   string
	Value string
}

// txtLookup resolves TXT records using the scan's resolver settings.
func txtLookup(ctx context.Context, cfg bbotconfig.Config, host string) ([]string, error) {
	timeout := cfg.DNSTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	resolver := net.DefaultResolver
	if len(cfg.DNSNameservers) > 0 {
		server := normalizeNameServer(cfg.DNSNameservers[0])
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: timeout}
				return d.DialContext(ctx, network, server)
			},
		}
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return resolver.LookupTXT(lookupCtx, host)
}

// caaLookup resolves CAA records. Go's standard resolver has no CAA support,
// so this issues a minimal RFC 1035 query against the configured (or system)
// name server.
func caaLookup(ctx context.Context, cfg bbotconfig.Config, host string) ([]caaRecord, error) {
	timeout := cfg.DNSTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	server := ""
	if len(cfg.DNSNameservers) > 0 {
		server = normalizeNameServer(cfg.DNSNameservers[0])
	}
	if server == "" {
		server = systemNameServer()
	}
	if server == "" {
		return nil, fmt.Errorf("no DNS name server available")
	}

	conn, err := net.DialTimeout("udp", server, timeout)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline := time.Now().Add(timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetDeadline(deadline)

	query, id, err := buildDNSQuery(host, 257 /* CAA */)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 64*1024)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	return parseDNSResponse(buf[:n], id, 257)
}

func normalizeNameServer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, port, err := net.SplitHostPort(raw); err == nil && port != "" {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(raw, ":") && !strings.Contains(raw, "]") {
		// Bare IPv6 address.
		return net.JoinHostPort(raw, "53")
	}
	return net.JoinHostPort(raw, "53")
}

func systemNameServer() string {
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" {
			return normalizeNameServer(fields[1])
		}
	}
	return ""
}

func buildDNSQuery(host string, qtype uint16) ([]byte, uint16, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return nil, 0, fmt.Errorf("empty DNS name")
	}
	id := uint16(time.Now().UnixNano() & 0xffff)
	packet := make([]byte, 12, 12+len(host)+6)
	binary.BigEndian.PutUint16(packet[0:], id)
	binary.BigEndian.PutUint16(packet[2:], 0x0100) // recursion desired
	binary.BigEndian.PutUint16(packet[4:], 1)      // QDCOUNT
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return nil, 0, fmt.Errorf("invalid DNS label %q", label)
		}
		packet = append(packet, byte(len(label)))
		packet = append(packet, label...)
	}
	packet = append(packet, 0)
	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:], qtype)
	binary.BigEndian.PutUint16(tail[2:], 1) // IN
	packet = append(packet, tail[:]...)
	return packet, id, nil
}

func parseDNSResponse(packet []byte, id, qtype uint16) ([]caaRecord, error) {
	if len(packet) < 12 {
		return nil, fmt.Errorf("short DNS response")
	}
	if binary.BigEndian.Uint16(packet[0:]) != id {
		return nil, fmt.Errorf("DNS response ID mismatch")
	}
	flags := binary.BigEndian.Uint16(packet[2:])
	if flags&0x000f != 0 {
		return nil, fmt.Errorf("DNS response error code %d", flags&0x000f)
	}
	qd := int(binary.BigEndian.Uint16(packet[4:]))
	an := int(binary.BigEndian.Uint16(packet[6:]))
	offset := 12
	var err error
	for i := 0; i < qd; i++ {
		offset, err = skipDNSName(packet, offset)
		if err != nil {
			return nil, err
		}
		offset += 4
		if offset > len(packet) {
			return nil, fmt.Errorf("truncated DNS question")
		}
	}
	var out []caaRecord
	for i := 0; i < an; i++ {
		offset, err = skipDNSName(packet, offset)
		if err != nil {
			return nil, err
		}
		if offset+10 > len(packet) {
			return nil, fmt.Errorf("truncated DNS answer")
		}
		rrType := binary.BigEndian.Uint16(packet[offset:])
		rdlen := int(binary.BigEndian.Uint16(packet[offset+8:]))
		offset += 10
		if offset+rdlen > len(packet) {
			return nil, fmt.Errorf("truncated DNS rdata")
		}
		rdata := packet[offset : offset+rdlen]
		offset += rdlen
		if rrType != qtype || len(rdata) < 2 {
			continue
		}
		tagLen := int(rdata[1])
		if 2+tagLen > len(rdata) {
			continue
		}
		out = append(out, caaRecord{
			Flags: rdata[0],
			Tag:   strings.ToLower(string(rdata[2 : 2+tagLen])),
			Value: string(rdata[2+tagLen:]),
		})
	}
	return out, nil
}

// skipDNSName advances past a possibly-compressed DNS name.
func skipDNSName(packet []byte, offset int) (int, error) {
	for {
		if offset >= len(packet) {
			return 0, fmt.Errorf("truncated DNS name")
		}
		length := int(packet[offset])
		if length == 0 {
			return offset + 1, nil
		}
		if length&0xc0 == 0xc0 {
			if offset+2 > len(packet) {
				return 0, fmt.Errorf("truncated DNS compression pointer")
			}
			return offset + 2, nil
		}
		if length&0xc0 != 0 {
			return 0, fmt.Errorf("unsupported DNS label type")
		}
		offset += 1 + length
	}
}
