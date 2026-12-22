package goftp

import (
	"strings"
	"testing"
	"time"
)

// TREE-3145: a server that offers the mode in MLST, but doesn't send it by
// default, is asked for it. Without it, a file of 0644 looked like one of
// 0600, as the "perm" fact tells only what this user may do.
func TestAsksForModesInMLST(t *testing.T) {
	for _, tc := range []struct{ feat, want string }{
		// pyftpdlib 2.2.0
		{"MLST type*;perm*;size*;modify*;unique*;unix.mode;unix.uid;unix.gid;", "OPTS MLST type;perm;size;modify;unique;unix.mode;"},
		// ProFTPD: selected already
		{"MLST modify*;perm*;size*;type*;unique*;UNIX.group*;UNIX.mode*;UNIX.owner*;", ""},
		{"MLST Type*;Size*;Modify*;", ""},
		{"MDTM", ""},
	} {
		s := newRecordingServer(t, tc.feat)
		c, err := DialConfig(Config{User: "u", Password: "p", Timeout: 5 * time.Second}, s.l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Delete("plain.txt"); err != nil {
			t.Error(err)
		}
		c.Close()
		got := ""
		for _, cmd := range s.sent() {
			if strings.HasPrefix(cmd, "OPTS") {
				got += cmd
			}
		}
		if got != tc.want {
			t.Errorf("%s: sent %q, want %q", tc.feat, got, tc.want)
		}
	}
}

func TestParseMLSTMode(t *testing.T) {
	for _, mode := range []string{"0640", "640", "0o640"} {
		info, err := parseMLST("type=file;perm=adfrw;unix.mode="+mode+"; a.txt", false)
		if err != nil {
			t.Errorf("%s: %v", mode, err)
		} else if info.Mode().Perm() != 0o640 {
			t.Errorf("%s: read as %v", mode, info.Mode())
		}
	}
	if _, err := parseMLST("type=file;unix.mode=rw-r--r--; a.txt", false); err == nil {
		t.Error("a mode that is no number was taken")
	}
}
