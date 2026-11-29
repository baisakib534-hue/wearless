package wearless

import "testing"

func TestKeepaliveStartStop(t *testing.T) {
	if err := StartKeepalive("ws://127.0.0.1:1/wearless/v1", "test-key", nil); err != nil {
		t.Fatal(err)
	}
	if err := StartKeepalive("ws://127.0.0.1:1/wearless/v1", "test-key", nil); err == nil {
		t.Fatal("expected second StartKeepalive to fail")
	}
	StopKeepalive()
	StopKeepalive()
	if err := StartKeepalive("ws://127.0.0.1:1/wearless/v1", "test-key", nil); err != nil {
		t.Fatal(err)
	}
	StopKeepalive()
}
