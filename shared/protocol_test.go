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

func TestDecodeRejectsBadVersion(t *testing.T) {
	frame := EncodeFrame(Frame{Type: FramePing})
	frame[0] = ProtocolVersion + 1
	if _, err := DecodeFrame(frame); err == nil {
		t.Fatal("expected bad-version error")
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

func TestDecodeUdpPayloadRejectsTruncatedAddress(t *testing.T) {
	if _, _, _, err := DecodeUdpPayload([]byte{1, 2}); err == nil {
		t.Fatal("expected short UDP payload error")
	}
}
