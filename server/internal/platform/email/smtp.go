package email

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Host, Port, Username, Password, From string
}

type SMTP struct {
	host, address, username, password string
	from                              *mail.Address
}

func NewSMTP(cfg Config) (*SMTP, error) {
	host := strings.TrimSpace(cfg.Host)
	port, err := strconv.Atoi(strings.TrimSpace(cfg.Port))
	if host == "" || strings.ContainsAny(host, "/\\ \t\r\n") || err != nil || port < 1 || port > 65535 || strings.TrimSpace(cfg.Username) == "" || cfg.Password == "" {
		return nil, errors.New("SMTP host, port, username and password are required")
	}
	from, err := mail.ParseAddress(strings.TrimSpace(cfg.From))
	if err != nil || from.Address == "" || strings.ContainsAny(from.Address, "\r\n") {
		return nil, errors.New("SMTP sender address is invalid")
	}
	return &SMTP{host: host, address: net.JoinHostPort(host, strconv.Itoa(port)), username: cfg.Username, password: cfg.Password, from: from}, nil
}

func (m *SMTP) Send(ctx context.Context, recipient, subject, body string) error {
	to, err := mail.ParseAddress(recipient)
	if err != nil || strings.ContainsAny(recipient+subject, "\r\n") || subject == "" || len(body) > 16*1024 {
		return errors.New("invalid outbound email")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", m.address)
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()
	_ = conn.SetDeadline(time.Now().Add(12 * time.Second))
	client, err := smtp.NewClient(conn, m.host)
	if err != nil {
		conn.Close()
		return errors.New("SMTP greeting failed")
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); !ok {
		return errors.New("SMTP server does not offer STARTTLS")
	}
	if err := client.StartTLS(&tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}); err != nil {
		return errors.New("SMTP TLS negotiation failed")
	}
	if err := client.Auth(smtp.PlainAuth("", m.username, m.password, m.host)); err != nil {
		return errors.New("SMTP authentication failed")
	}
	if err := client.Mail(m.from.Address); err != nil {
		return errors.New("SMTP sender rejected")
	}
	if err := client.Rcpt(to.Address); err != nil {
		return errors.New("SMTP recipient rejected")
	}
	writer, err := client.Data()
	if err != nil {
		return errors.New("SMTP message rejected")
	}
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", m.from.String(), to.String(), subject, base64Lines([]byte(body)))
	if _, err = writer.Write([]byte(message)); err != nil {
		_ = writer.Close()
		return errors.New("SMTP message write failed")
	}
	if err = writer.Close(); err != nil {
		return errors.New("SMTP message delivery failed")
	}
	if err = client.Quit(); err != nil {
		return errors.New("SMTP completion failed")
	}
	return nil
}

func base64Lines(value []byte) string {
	encoded := base64.StdEncoding.EncodeToString(value)
	lines := make([]string, 0, (len(encoded)+75)/76)
	for len(encoded) > 76 {
		lines = append(lines, encoded[:76])
		encoded = encoded[76:]
	}
	if encoded != "" {
		lines = append(lines, encoded)
	}
	return strings.Join(lines, "\r\n")
}
