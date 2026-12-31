package adbport

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"time"
)

const (
	cnxn         uint32 = 0x4e584e43
	stls         uint32 = 0x534c5453
	version             = 0x01000000
	maxBanner           = 4096 // MAX_PAYLOAD_V1, before payload negotiation.
	skipChecksum        = 0x01000001
	maxPayload          = 1 << 20
	probeTimeout        = 1200 * time.Millisecond
)

type header struct {
	Command, Arg0, Arg1, Length, Checksum, Magic uint32
}

// AOSP adb.cpp send_tls_request: exactly STLS(version, 0) with no payload.
var tlsRequest = header{stls, version, 0, 0, 0, ^stls}

func readSTLS(c net.Conn) bool {
	var h header
	return binary.Read(c, binary.LittleEndian, &h) == nil && h == tlsRequest
}

// Probe only a disposable health connection, never authorize a later dial.
func Probe(ctx context.Context, c net.Conn) bool {
	deadline := time.Now().Add(probeTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if c.SetDeadline(deadline) != nil {
		return false
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	const banner = "host::\x00"
	h := header{cnxn, skipChecksum, maxPayload, uint32(len(banner)), checksum([]byte(banner)), ^cnxn}
	if binary.Write(c, binary.LittleEndian, h) != nil {
		return false
	}
	_, err := io.WriteString(c, banner)
	return err == nil && readSTLS(c) && ctx.Err() == nil
}

func checksum(body []byte) uint32 {
	var sum uint32
	for _, b := range body {
		sum += uint32(b)
	}
	return sum
}

// AOSP transport.cpp supported_features (through Android 17). Only known
// capability names can leave before STLS, never a free-form host property.
// Fail closed on new features: dropping e.g. delayed_ack breaks negotiation.
func hostBanner(banner string) bool {
	banner = strings.TrimSuffix(banner, "\x00")
	if banner == "host::" {
		return true
	}
	features, ok := strings.CutPrefix(banner, "host::features=")
	if !ok {
		return false
	}
	features = strings.TrimSuffix(features, ";")
	if features == "" {
		return true
	}
	seen := make(map[string]bool)
	for f := range strings.SplitSeq(features, ",") {
		switch f {
		case "shell_v2", "cmd", "stat_v2", "ls_v2", "libusb", "push_sync", "apex",
			"fixed_push_mkdir", "abb", "fixed_push_symlink_timestamp", "abb_exec",
			"remount_shell", "track_app", "sendrecv_v2", "sendrecv_v2_brotli",
			"sendrecv_v2_lz4", "sendrecv_v2_zstd", "sendrecv_v2_dry_run_send",
			"delayed_ack", "openscreen_mdns", "devicetracker_proto_format",
			"devraw", "app_info", "server_status", "track_mdns":
			if seen[f] {
				return false
			}
			seen[f] = true
		default:
			return false
		}
	}
	return true
}

// Handshake gates the actual socket. Read exactly one bounded host CNXN,
// preserving the negotiated features and leaving any pipelined bytes unread.
// Only after adbd's exact STLS may Join carry the host STLS and end-to-end TLS.
func (r *Route) Handshake(e Endpoint, host, device net.Conn) bool {
	if !e.Auto() || !r.Current(e) || host.SetDeadline(time.Now().Add(5*time.Second)) != nil {
		return false
	}
	var h header
	if binary.Read(host, binary.LittleEndian, &h) != nil ||
		h.Command != cnxn || h.Magic != ^cnxn || (h.Arg0 != version && h.Arg0 != skipChecksum) ||
		h.Arg1 < maxBanner || h.Arg1 > maxPayload || h.Arg1&(h.Arg1-1) != 0 ||
		h.Length < 6 || h.Length > maxBanner {
		return false
	}
	body := make([]byte, h.Length)
	if _, err := io.ReadFull(host, body); err != nil || !hostBanner(string(body)) {
		return false
	}
	if h.Checksum != checksum(body) && !(h.Arg0 == skipChecksum && h.Checksum == 0) {
		return false
	}
	if !r.Current(e) || device.SetDeadline(time.Now().Add(probeTimeout)) != nil ||
		binary.Write(device, binary.LittleEndian, h) != nil {
		return false
	}
	if _, err := device.Write(body); err != nil || !readSTLS(device) || !r.Current(e) {
		return false
	}
	if binary.Write(host, binary.LittleEndian, tlsRequest) != nil {
		return false
	}
	return device.SetDeadline(time.Time{}) == nil && host.SetDeadline(time.Time{}) == nil && r.Current(e)
}
