package goftp

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// recordingServer is a minimal FTP server on loopback that logs in anyone
// and records every command line it is sent.
type recordingServer struct {
	l    net.Listener
	feat string // the features, one on a line
	mu   sync.Mutex
	cmds []string
}

func newRecordingServer(t *testing.T, feat ...string) *recordingServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &recordingServer{l: l, feat: " UTF8\r\n"}
	for _, f := range feat {
		s.feat += " " + f + "\r\n"
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *recordingServer) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	fmt.Fprint(c, "220 ready\r\n")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.cmds = append(s.cmds, line)
		s.mu.Unlock()
		verb := strings.ToUpper(strings.Fields(line + " x")[0])
		switch verb {
		case "USER":
			fmt.Fprint(c, "331 password\r\n")
		case "PASS":
			fmt.Fprint(c, "230 in\r\n")
		case "FEAT":
			fmt.Fprint(c, "211-Features\r\n"+s.feat+"211 End\r\n")
		case "QUIT":
			fmt.Fprint(c, "221 bye\r\n")
			return
		default:
			fmt.Fprint(c, "250 ok\r\n")
		}
	}
}

func (s *recordingServer) sent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.cmds...)
}

// TREE-2902: a CR, LF or NUL in a command's argument would end the command
// there and send what follows as another one. Such a command is refused,
// and nothing of it reaches the server.
func TestCommandWithLineBreakRefused(t *testing.T) {
	s := newRecordingServer(t)
	c, err := DialConfig(Config{User: "u", Password: "p", Timeout: 5 * time.Second}, s.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, name := range []string{"x.txt\r\nDELE victim.txt", "x.txt\nDELE victim.txt", "x.txt\rDELE victim.txt", "x.txt\x00DELE victim.txt"} {
		if err := c.Delete(name); err == nil {
			t.Errorf("Delete(%q) gave no error", name)
		}
	}
	for _, cmd := range s.sent() {
		if strings.Contains(cmd, "victim") {
			t.Errorf("the server was sent %q", cmd)
		}
	}
	// a plain name still goes through, on the same client
	if err := c.Delete("plain.txt"); err != nil {
		t.Errorf("Delete(plain.txt): %v", err)
	}
	found := false
	for _, cmd := range s.sent() {
		found = found || cmd == "DELE plain.txt"
	}
	if !found {
		t.Errorf("DELE plain.txt was not sent: %q", s.sent())
	}
}

// syncBuffer is a Logger that can be read while a connection writes to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TREE-3014: each message in the log is one line. A refused command, or a
// server's reply of several lines, showed its line breaks as they were, so a
// path could add a line to the log that looks like goftp's own.
func TestLogHasNoForgedLines(t *testing.T) {
	s := newRecordingServer(t)
	var log syncBuffer
	c, err := DialConfig(Config{User: "u", Password: "p", Timeout: 5 * time.Second, Logger: &log}, s.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Delete("x.txt\r\ngoftp: 9.999 #1 forged\x1b[2J\x00"); err == nil {
		t.Error("a path with a line break was sent")
	}
	if err := c.Delete("caf\xe9\tfile"); err != nil { // Latin-1: no UTF-8, and kept
		t.Error(err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(log.String(), "\n"), "\n") {
		if !strings.HasPrefix(line, "goftp: ") || strings.HasPrefix(line, "goftp: 9.999") {
			t.Errorf("a line that goftp didn't write: %q", line)
		}
		if strings.ContainsAny(line, "\r\x1b\x00") {
			t.Errorf("control characters in the log: %q", line)
		}
	}
	for _, want := range []string{`x.txt\r\ngoftp: 9.999 #1 forged\x1b[2J\x00`, "DELE caf\xe9\tfile\n"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log doesn't show %q:\n%s", want, log.String())
		}
	}
}
