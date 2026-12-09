package goftp

import (
	"bufio"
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
	mu   sync.Mutex
	cmds []string
}

func newRecordingServer(t *testing.T) *recordingServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &recordingServer{l: l}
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
			fmt.Fprint(c, "211-Features\r\n UTF8\r\n211 End\r\n")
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
