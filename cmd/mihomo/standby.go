package main

import (
	"log"
	"net"
	"sync"
)

// standbyHolder temporarily binds the plugin's declared TCP redirect port (e.g. 7892 on LAN)
// and loopback UDP DNS port (1058) while the mihomo core binary is being downloaded or self-extracted
// (UPX decompression takes ~5s on A53 cores).
//
// Why this exists:
// ZTEPlus host's `waitReady` gives a service plugin only 30s to make ALL declared ports reachable
// (TCP connect on <LAN_IP>:redirPort, UDP DNS response on 127.0.0.1:dnsPort). Slim packages do not
// bundle the core; without a temporary holder, nothing listens on 7892 during download and the host
// aborts startup with "等待服务端口就绪: context deadline exceeded dial tcp ...:7892: connection refused".
//
// It releases both sockets cleanly right before mihomo starts (and on shutdown).
type standbyHolder struct {
	mu     sync.Mutex
	closed bool
	lnTCP  net.Listener
	pcUDP  net.PacketConn
	wg     sync.WaitGroup
}

func startStandbyListeners(redirPort, dnsPort int, lanIP string) *standbyHolder {
	h := &standbyHolder{}

	// 1. TCP listener on 0.0.0.0:redirPort (covers LAN_IP and 127.0.0.1 probes, matching mihomo redir-port).
	if redirPort > 0 {
		ln, err := net.Listen("tcp", net.JoinHostPort("0.0.0.0", itoaPort(redirPort)))
		if err != nil {
			log.Printf("[standby] tcp :%d bind skipped: %v", redirPort, err)
		} else {
			h.lnTCP = ln
			h.wg.Add(1)
			go func() {
				defer h.wg.Done()
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					// Immediately close: readiness probe only requires a successful TCP handshake.
					_ = c.Close()
				}
			}()
		}
	}

	// 2. UDP DNS responder on 127.0.0.1:dnsPort (answers host readiness query with valid QR response).
	if dnsPort > 0 {
		pc, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", itoaPort(dnsPort)))
		if err != nil {
			log.Printf("[standby] udp 127.0.0.1:%d bind skipped: %v", dnsPort, err)
		} else {
			h.pcUDP = pc
			h.wg.Add(1)
			go func() {
				defer h.wg.Done()
				buf := make([]byte, 1500)
				for {
					n, addr, err := pc.ReadFrom(buf)
					if err != nil {
						return
					}
					if n < 12 {
						continue
					}
					// Build minimal RFC1035 NOERROR response: copy ID + question, QR=1, RA=1, QDCOUNT preserved, ANCOUNT=0.
					// Find end of question section (QNAME labels + QTYPE + QCLASS).
					qEnd := 12
					for qEnd < n {
						l := int(buf[qEnd])
						qEnd++
						if l == 0 {
							break
						}
						if l&0xc0 != 0 {
							qEnd++
							break
						}
						qEnd += l
						if qEnd > n {
							qEnd = n
							break
						}
					}
					qEnd += 4
					if qEnd > n {
						qEnd = n
					}
					resp := make([]byte, qEnd)
					copy(resp, buf[:qEnd])
					resp[2] = 0x81            // QR=1, Opcode=0, RD=1
					resp[3] = 0x80            // RA=1, RCODE=0
					resp[6], resp[7] = 0, 0   // ANCOUNT=0
					resp[8], resp[9] = 0, 0   // NSCOUNT=0
					resp[10], resp[11] = 0, 0 // ARCOUNT=0
					_, _ = pc.WriteTo(resp, addr)
				}
			}()
		}
	}
	return h
}

// Stop closes standby sockets and waits for accept/read loops to exit so mihomo can bind immediately.
func (h *standbyHolder) Stop() {
	if h == nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	if h.lnTCP != nil {
		_ = h.lnTCP.Close()
	}
	if h.pcUDP != nil {
		_ = h.pcUDP.Close()
	}
	h.mu.Unlock()
	h.wg.Wait()
}

func itoaPort(p int) string {
	if p <= 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for p > 0 {
		i--
		b[i] = byte('0' + p%10)
		p /= 10
	}
	return string(b[i:])
}
