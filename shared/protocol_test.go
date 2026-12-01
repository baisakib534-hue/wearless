package protocol

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	original := Frame{
		Version:   ProtocolVersion,
		Type:      FrameData,
		RequestID: 0x0102030405060708,
		Payload:   []byte("example.com:443"),
	}
	decoded, err := DecodeFrame(EncodeFrame(original))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Version != original.Version || decoded.Type != original.Type ||
		decoded.RequestID != original.RequestID || !bytes.Equal(decoded.Payload, original.Payload) {
		t.Fatalf("decoded = %+v, want %+v", decoded, original)
	}
}

// A deployed version 1 peer must keep working: v1 TCP frames still decode on
// this build, and only frames above ProtocolVersion are rejected.
func TestDecodeAcceptsLegacyVersionOne(t *testing.T) {
	legacy := EncodeFrame(Frame{Version: 1, Type: FrameConnectRequest, Payload: []byte("example.com:443")})
	legacy[0] = MinProtocolVersion
	decoded, err := DecodeFrame(legacy)
	if err != nil {
		t.Fatalf("v1 frame rejected: %v", err)
	}
	if decoded.Version != 1 || decoded.Type != FrameConnectRequest || string(decoded.Payload) != "example.com:443" {
		t.Fatalf("decoded v1 frame = %+v", decoded)
	}
}

func TestDecodeRejectsBadVersion(t *testing.T) {
	frame := EncodeFrame(Frame{Type: FramePing})
	frame[0] = ProtocolVersion + 1
	_, err := DecodeFrame(frame)
	if err == nil {
		t.Fatal("expected bad-version error")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("supported 1 and 2")) {
		t.Fatalf("error must name supported versions, got %q", err.Error())
	}
}

func TestEncodeUsesCurrentProtocolVersion(t *testing.T) {
	frame := EncodeFrame(Frame{Type: FrameUdpSend})
	if frame[0] != ProtocolVersion {
		t.Fatalf("encoded version = %d, want %d", frame[0], ProtocolVersion)
	}
	if ProtocolVersion != 2 || MinProtocolVersion != 1 {
		t.Fatalf("versions = current %d min %d, want current 2 min 1", ProtocolVersion, MinProtocolVersion)
	}
}

func TestEncodeDecodeUdpSendRoundTrip(t *testing.T) {
	original := Frame{
		Version:   ProtocolVersion,
		Type:      FrameUdpSend,
		RequestID: 0x0102030405060708,
		Payload:   EncodeUdpPayload(netip.MustParseAddr("1.1.1.1"), 53, []byte("dns-query")),
	}
	decoded, err := DecodeFrame(EncodeFrame(original))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Version != original.Version || decoded.Type != original.Type ||
		decoded.RequestID != original.RequestID || !bytes.Equal(decoded.Payload, original.Payload) {
		t.Fatalf("decoded = %+v, want %+v", decoded, original)
	}
	ip, port, datagram, err := DecodeUdpPayload(decoded.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if ip.String() != "1.1.1.1" || port != 53 || string(datagram) != "dns-query" {
		t.Fatalf("decoded UDP payload = %s %d %q", ip, port, datagram)
	}
}

func TestEncodeDecodeUdpDataIPv4RoundTrip(t *testing.T) {
	payload := EncodeUdpPayload(netip.MustParseAddr("93.184.216.34"), 443, []byte{0xde, 0xad, 0xbe})
	if len(payload) != udpHeaderLength+3 {
		t.Fatalf("payload length = %d, want %d", len(payload), udpHeaderLength+3)
	}
	ip, port, datagram, err := DecodeUdpPayload(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !ip.Is4() || ip.String() != "93.184.216.34" || port != 443 || len(datagram) != 3 {
		t.Fatalf("decoded = %s %d %v", ip, port, datagram)
	}
}

func TestDecodeUdpPayloadRejectsTruncatedAddress(t *testing.T) {
	if _, _, _, err := DecodeUdpPayload([]byte{1, 2}); err == nil {
		t.Fatal("expected short UDP payload error")
	}
}
