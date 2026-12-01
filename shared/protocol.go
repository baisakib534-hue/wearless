package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
)

const (
	ProtocolVersion  byte = 1
	HandshakePath         = "/wearless/v1"
	maxFrame              = 32 * 1024
	headerLength          = 10
	udpAddressLength      = 16
	udpPortOffset         = 16
	udpDataOffset         = 18
	udpHeaderLength       = 18
)

type FrameType byte

const (
	FrameInvalid FrameType = iota
	FrameConnectRequest
	FrameConnectResponse
	FrameData
	FrameClose
	FramePing
	FramePong
	FrameError
	FrameUdpSend
	FrameUdpData
)

func (t FrameType) String() string {
	switch t {
	case FrameConnectRequest:
		return "CONNECT_REQUEST"
	case FrameConnectResponse:
		return "CONNECT_RESPONSE"
	case FrameData:
		return "DATA"
	case FrameClose:
		return "CLOSE"
	case FramePing:
		return "PING"
	case FramePong:
		return "PONG"
	case FrameError:
		return "ERROR"
	case FrameUdpSend:
		return "UDP_SEND"
	case FrameUdpData:
		return "UDP_DATA"
	default:
		return fmt.Sprintf("INVALID_%d", byte(t))
	}
}

type Frame struct {
	Version   byte
	Type      FrameType
	RequestID uint64
	Payload   []byte
}

func EncodeFrame(frame Frame) []byte {
	buf := make([]byte, headerLength+len(frame.Payload))
	buf[0] = ProtocolVersion
	buf[1] = byte(frame.Type)
	binary.BigEndian.PutUint64(buf[2:headerLength], frame.RequestID)
	copy(buf[headerLength:], frame.Payload)
	return buf
}

func DecodeFrame(input []byte) (Frame, error) {
	if len(input) == 0 {
		return Frame{}, errors.New("protocol: empty frame")
	}
	if len(input) < headerLength {
		return Frame{}, fmt.Errorf("protocol: short header: got %d bytes, want %d", len(input), headerLength)
	}
	if input[0] != ProtocolVersion {
		return Frame{}, fmt.Errorf("protocol: unsupported version %d", input[0])
	}
	if len(input) > maxFrame {
		return Frame{}, fmt.Errorf("protocol: frame too large: %d bytes, max %d", len(input), maxFrame)
	}
	frameType := FrameType(input[1])
	if frameType == FrameInvalid {
		return Frame{}, errors.New("protocol: invalid frame type 0")
	}
	payload := make([]byte, len(input)-headerLength)
	copy(payload, input[headerLength:])
	return Frame{
		Version:   input[0],
		Type:      frameType,
		RequestID: binary.BigEndian.Uint64(input[2:headerLength]),
		Payload:   payload,
	}, nil
}

func EncodeUdpPayload(ip netip.Addr, port uint16, datagram []byte) []byte {
	address := ip.As16()
	payload := make([]byte, udpHeaderLength+len(datagram))
	copy(payload, address[:])
	binary.BigEndian.PutUint16(payload[udpPortOffset:], port)
	copy(payload[udpDataOffset:], datagram)
	return payload
}

func DecodeUdpPayload(payload []byte) (netip.Addr, uint16, []byte, error) {
	if len(payload) < udpHeaderLength {
		return netip.Addr{}, 0, nil, fmt.Errorf("protocol: short UDP payload: got %d bytes, want at least %d", len(payload), udpHeaderLength)
	}
	var address [16]byte
	copy(address[:], payload[:udpAddressLength])
	ip := netip.AddrFrom16(address)
	if ip.Is4In6() {
		ip = ip.Unmap()
	}
	port := binary.BigEndian.Uint16(payload[udpPortOffset:udpDataOffset])
	datagram := make([]byte, len(payload)-udpHeaderLength)
	copy(datagram, payload[udpDataOffset:])
	return ip, port, datagram, nil
}

func MaxFrame() int { return maxFrame }
