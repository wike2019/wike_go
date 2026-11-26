// Package mailertest 提供测试用的内存 SMTP 服务，只支持明文连接
package mailertest

import (
	"bufio"
	"encoding/base64"
	"net"
	"strings"
	"sync"
	"testing"
)

// Message 为服务收到的一封邮件
type Message struct {
	Username, Password string
	From               string
	To                 []string
	Data               string
}

// Server 的 Auth 为 EHLO 中声明的认证方式，为空表示不支持认证；Password 不为空时校验登录密码
type Server struct {
	Host     string
	Port     int
	Auth     []string
	Password string

	mu       sync.Mutex
	messages []Message
}

func NewServer(t *testing.T, auth ...string) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := &Server{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Auth: auth}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *Server) Messages() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.messages...)
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	reply := func(lines ...string) {
		for _, l := range lines {
			conn.Write([]byte(l + "\r\n"))
		}
	}
	readLine := func() (string, bool) {
		line, err := r.ReadString('\n')
		return strings.TrimRight(line, "\r\n"), err == nil
	}
	decode := func(s string) string {
		b, _ := base64.StdEncoding.DecodeString(s)
		return string(b)
	}
	var msg Message
	reply("220 mailertest ready")
	for {
		line, ok := readLine()
		if !ok {
			return
		}
		cmd, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(cmd) {
		case "EHLO", "HELO":
			if len(s.Auth) > 0 {
				reply("250-mailertest", "250 AUTH "+strings.Join(s.Auth, " "))
			} else {
				reply("250 mailertest")
			}
		case "AUTH":
			mech, initial, _ := strings.Cut(arg, " ")
			switch mech {
			case "PLAIN":
				parts := strings.Split(decode(initial), "\x00")
				if len(parts) == 3 {
					msg.Username, msg.Password = parts[1], parts[2]
				}
			case "LOGIN":
				reply("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := readLine()
				reply("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, _ := readLine()
				msg.Username, msg.Password = decode(u), decode(p)
			}
			if s.Password != "" && msg.Password != s.Password {
				reply("535 authentication failed")
				continue
			}
			reply("235 ok")
		case "MAIL":
			msg.From = strings.Trim(arg[len("FROM:"):], "<>")
			reply("250 ok")
		case "RCPT":
			to := strings.Trim(arg[len("TO:"):], "<>")
			if strings.HasPrefix(to, "reject") {
				reply("550 no such user")
				continue
			}
			msg.To = append(msg.To, to)
			reply("250 ok")
		case "DATA":
			reply("354 go ahead")
			var data strings.Builder
			for {
				l, ok := readLine()
				if !ok || l == "." {
					break
				}
				data.WriteString(strings.TrimPrefix(l, ".") + "\r\n")
			}
			msg.Data = data.String()
			s.mu.Lock()
			s.messages = append(s.messages, msg)
			s.mu.Unlock()
			reply("250 queued")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}
