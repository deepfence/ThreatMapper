package sendemail

import (
	"bufio"
	"encoding/base64"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/deepfence/ThreatMapper/deepfence_server/model"
)

// fakeSMTPServer advertises only AUTH LOGIN, like smtp.office365.com.
type fakeSMTPServer struct {
	listener net.Listener
	mu       sync.Mutex
	username string
	password string
	data     string
}

func newFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTPServer{listener: l}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go s.handle(conn)
		}
	}()
	t.Cleanup(func() { l.Close() })
	return s
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	readLine := func() (string, bool) {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", false
		}
		return strings.TrimRight(line, "\r\n"), true
	}
	decode := func(v string) string {
		b, _ := base64.StdEncoding.DecodeString(v)
		return string(b)
	}

	write("220 localhost ESMTP")
	for {
		line, ok := readLine()
		if !ok {
			return
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			write("250-localhost")
			write("250 AUTH LOGIN XOAUTH2")
		case cmd == "AUTH LOGIN":
			write("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
			user, ok := readLine()
			if !ok {
				return
			}
			write("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
			pass, ok := readLine()
			if !ok {
				return
			}
			s.mu.Lock()
			s.username, s.password = decode(user), decode(pass)
			s.mu.Unlock()
			write("235 2.7.0 Authentication successful")
		case strings.HasPrefix(cmd, "AUTH"):
			write("504 5.7.4 Unrecognized authentication type")
		case strings.HasPrefix(cmd, "MAIL"), strings.HasPrefix(cmd, "RCPT"):
			write("250 OK")
		case cmd == "DATA":
			write("354 Start mail input")
			var body strings.Builder
			for {
				l, ok := readLine()
				if !ok {
					return
				}
				if l == "." {
					break
				}
				body.WriteString(l + "\n")
			}
			s.mu.Lock()
			s.data = body.String()
			s.mu.Unlock()
			write("250 OK")
		case cmd == "QUIT":
			write("221 Bye")
			return
		default:
			write("502 Command not implemented")
		}
	}
}

func TestSMTPSendWithLoginOnlyServer(t *testing.T) {
	server := newFakeSMTPServer(t)
	_, port, err := net.SplitHostPort(server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	sender := &emailSenderSMTP{
		emailSenderCommon{
			emailConfig: model.EmailConfigurationAdd{
				EmailID:  "noreply@example.com",
				SMTP:     "127.0.0.1",
				Port:     port,
				Password: "secret",
			},
		},
	}

	err = sender.Send([]string{"user@example.com"}, "Test subject", "Test body", "", nil)
	if err != nil {
		t.Fatalf("Send() returned error: %v", err)
	}

	server.mu.Lock()
	defer server.mu.Unlock()
	if server.username != "noreply@example.com" || server.password != "secret" {
		t.Fatalf("unexpected AUTH LOGIN credentials: %q / %q", server.username, server.password)
	}
	if !strings.Contains(server.data, "Test subject") {
		t.Fatalf("email body not delivered, got %q", server.data)
	}
}
