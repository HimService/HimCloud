package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/features"
)

// Message 定義外寄電子郵件內容。
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender 抽象郵件發送介面，便於替換實作或於單元測試注入 Mock。
type Sender interface {
	Send(ctx context.Context, cfg features.SMTPSettings, msg Message) error
}

// SMTPSender 為純 Go 標準庫實作的 SMTP / STARTTLS / SMTPS 寄信器。
type SMTPSender struct {
	DialTimeout time.Duration
}

// NewSMTPSender 建立預設超時為 15 秒的 SMTP 寄信器。
func NewSMTPSender() *SMTPSender {
	return &SMTPSender{DialTimeout: 15 * time.Second}
}

// BuildRawMessage 組裝標準 RFC 5322 UTF-8 純文字郵件並防止 Header Injection。
func BuildRawMessage(from, to, subject, body string) ([]byte, error) {
	if strings.ContainsAny(from, "\r\n") || strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return nil, errors.New("郵件標頭包含非法換行字元")
	}
	if _, err := mail.ParseAddress(from); err != nil {
		return nil, fmt.Errorf("寄件者位址格式無效: %w", err)
	}
	if _, err := mail.ParseAddress(to); err != nil {
		return nil, fmt.Errorf("收件者位址格式無效: %w", err)
	}
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + subject + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return []byte(b.String()), nil
}

// Send 透過 SMTP 伺服器發送郵件。
func (s *SMTPSender) Send(ctx context.Context, cfg features.SMTPSettings, msg Message) error {
	if !cfg.Enabled {
		return errors.New("SMTP 郵件服務尚未在管理後台啟用")
	}
	if cfg.Host == "" || cfg.From == "" {
		return errors.New("SMTP 設定不完整：缺少主機或寄件者位址")
	}
	fromAddr, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return fmt.Errorf("無效的寄件者位址: %w", err)
	}
	toAddr, err := mail.ParseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("無效的收件者位址: %w", err)
	}
	raw, err := BuildRawMessage(cfg.From, msg.To, msg.Subject, msg.Body)
	if err != nil {
		return err
	}

	timeout := s.DialTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", cfg.Port))
	dialer := &net.Dialer{Timeout: timeout}
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	if cfg.UseTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("無法連線至 SMTP 伺服器 %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("建立 SMTP 連線失敗: %w", err)
	}
	defer client.Close()

	if !cfg.UseTLS && cfg.UseSTARTTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("SMTP STARTTLS 協商失敗: %w", err)
			}
		}
	}

	if cfg.Username != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 認證失敗: %w", err)
		}
	}

	if err := client.Mail(fromAddr.Address); err != nil {
		return fmt.Errorf("SMTP MAIL FROM 失敗: %w", err)
	}
	if err := client.Rcpt(toAddr.Address); err != nil {
		return fmt.Errorf("SMTP RCPT TO 失敗: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA 失敗: %w", err)
	}
	if _, err := wc.Write(raw); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}
