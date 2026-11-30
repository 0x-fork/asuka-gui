package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// deviceList is one of track-devices' lists: its length in four hex digits,
// then its lines.
func deviceList(lines ...string) string {
	s := ""
	for _, l := range lines {
		s += l + "\n"
	}
	return fmt.Sprintf("%04x%s", len(s), s)
}

// TestReadDeviceLists: the device's forward is made again each time it
// connects again (adb reconnect, as captured from adb track-devices),
// once each time, and not for other devices' changes.
func TestReadDeviceLists(t *testing.T) {
	stream := deviceList("emulator-5554\tdevice", "emulator-5556\tdevice") +
		deviceList("emulator-5554\tdevice", "emulator-5556\toffline") +
		deviceList("emulator-5554\tdevice") +
		deviceList("emulator-5554\tdevice", "emulator-5556\toffline") +
		deviceList("emulator-5554\tdevice", "emulator-5556\tauthorizing") +
		deviceList("emulator-5554\tdevice", "emulator-5556\tdevice") +
		deviceList("emulator-5554\toffline", "emulator-5556\tdevice") +
		deviceList("emulator-5554\tdevice", "emulator-5556\tdevice")
	backs := 0
	err := readDeviceLists(strings.NewReader(stream), "emulator-5556", func() { backs++ })
	if err != io.EOF {
		t.Fatal(err)
	}
	// The first list, and after the reconnect.
	if backs != 2 {
		t.Errorf("made again %d times, not 2", backs)
	}
	if err := readDeviceLists(strings.NewReader("00zz"), "emulator-5556", func() {}); err == nil || strings.Contains(err.Error(), "EOF") {
		t.Errorf("a bad length: %v", err)
	}
}

// TestFollowAdb follows a fake adb server: the device's forward is made
// as following begins, again as the device connects again, and again
// when the server is started again (it forgot every forward); stop
// ends it.
func TestFollowAdb(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conns := make(chan net.Conn)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	backs := make(chan struct{}, 10)
	stop := followAdb(ln.Addr().String(), "emulator-5556", func() { backs <- struct{}{} }, nil)
	defer stop()
	// serve takes a follower's connection: it must ask for the devices.
	serve := func() net.Conn {
		c := <-conns
		r := bufio.NewReader(c)
		req := make([]byte, 4+len("host:track-devices"))
		if _, err := io.ReadFull(r, req); err != nil || string(req) != "0012host:track-devices" {
			t.Fatalf("asked %q (%v)", req, err)
		}
		io.WriteString(c, "OKAY")
		return c
	}
	made := func(why string) {
		t.Helper()
		select {
		case <-backs:
		case <-time.After(time.Minute): // a hang, not a pass or fail on time
			t.Fatalf("not made again %s", why)
		}
	}
	c := serve()
	io.WriteString(c, deviceList("emulator-5556\tdevice"))
	made("as following begins")
	io.WriteString(c, deviceList("emulator-5556\toffline")+deviceList("emulator-5556\tdevice"))
	made("as the device connected again")
	c.Close() // the server went
	c = serve()
	io.WriteString(c, deviceList("emulator-5556\tdevice"))
	made("as the server was started again")
	stop()
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("the follower's connection after stop: %v", err)
	}
	if len(backs) != 0 {
		t.Errorf("made %d more times", len(backs))
	}
}
