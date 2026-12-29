package main

import (
	"net"
	"testing"
	"time"
)

func TestStandbyListenersAnswerProbesAndReleaseCleanly(t *testing.T) {
	// Allocate free TCP and UDP ports
	l0, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tcpPort := l0.Addr().(*net.TCPAddr).Port
	_ = l0.Close()

	p0, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udpPort := p0.LocalAddr().(*net.UDPAddr).Port
	_ = p0.Close()

	h := startStandbyListeners(tcpPort, udpPort, "127.0.0.1")
	if h.lnTCP == nil || h.pcUDP == nil {
		t.Fatalf("expected both TCP and UDP standby listeners to bind, got tcp=%v udp=%v", h.lnTCP, h.pcUDP)
	}

	// TCP connect probe must succeed
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoaPort(tcpPort)), time.Second)
	if err != nil {
		t.Fatalf("TCP standby probe dial failed: %v", err)
	}
	_ = c.Close()

	// UDP DNS probe (same query bytes as ZTEPlus host runner.go)
	uc, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", itoaPort(udpPort)))
	if err != nil {
		t.Fatalf("UDP dial failed: %v", err)
	}
	query := []byte{0x52, 0x50, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 9, 'l', 'o', 'c', 'a', 'l', 'h', 'o', 's', 't', 0, 0, 1, 0, 1}
	_ = uc.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := uc.Write(query); err != nil {
		t.Fatalf("UDP write failed: %v", err)
	}
	buf := make([]byte, 512)
	n, err := uc.Read(buf)
	_ = uc.Close()
	if err != nil {
		t.Fatalf("UDP standby DNS read failed: %v", err)
	}
	if n < 12 || buf[0] != query[0] || buf[1] != query[1] || buf[2]&0x80 == 0 {
		t.Fatalf("invalid DNS response from standby: %v (len=%d)", buf[:n], n)
	}

	// After Stop(), both ports must be immediately re-bindable by mihomo
	h.Stop()
	l2, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", itoaPort(tcpPort)))
	if err != nil {
		t.Fatalf("TCP port not released after standby Stop: %v", err)
	}
	_ = l2.Close()
	u2, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", itoaPort(udpPort)))
	if err != nil {
		t.Fatalf("UDP port not released after standby Stop: %v", err)
	}
	_ = u2.Close()
}
