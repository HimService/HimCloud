package features

import "testing"

func TestMatchDomainPolicy(t *testing.T) {
	if !MatchDomainPolicy("files.example.com", []string{"example.com"}, nil) {
		t.Fatal("應允許白名單子網域")
	}
	if MatchDomainPolicy("evil.com", []string{"example.com"}, nil) {
		t.Fatal("不應允許非白名單網域")
	}
	if MatchDomainPolicy("sub.bad.org", nil, []string{"bad.org"}) {
		t.Fatal("黑名單子網域應被封鎖")
	}
	if MatchDomainPolicy("bad.example.com", []string{"example.com"}, []string{"bad.example.com"}) {
		t.Fatal("黑名單應優先於白名單")
	}
}

func TestSettingsValidationAndMasking(t *testing.T) {
	s := DefaultSettings()
	s.SMTP.Enabled = true
	s.SMTP.Host = "smtp.example.com"
	s.SMTP.Port = 587
	s.SMTP.From = "MyCloud <noreply@example.com>"
	s.SMTP.Password = "super-secret"
	s.Metrics.Enabled = true
	s.Metrics.BearerToken = "prom-token"

	if err := s.NormalizeAndValidate(); err != nil {
		t.Fatalf("合法設定不應報錯: %v", err)
	}

	masked := s.Masked()
	if masked.SMTP.Password != "" || !masked.SMTP.HasPassword {
		t.Fatal("SMTP 密碼應遮蔽並標記 has_password=true")
	}
	if masked.Metrics.BearerToken != "" || !masked.Metrics.HasToken {
		t.Fatal("Metrics token 應遮蔽並標記 has_token=true")
	}

	s.SMTP.From = "invalid-email"
	if err := s.NormalizeAndValidate(); err == nil {
		t.Fatal("無效寄件者格式應驗證失敗")
	}
}

func TestExtendedFeatureTogglesAndMasking(t *testing.T) {
	s := DefaultSettings()
	if s.Storage.AtRestEncryptionEnabled || s.Storage.ReplicationEnabled || s.Integrity.ScrubEnabled || s.Integrity.OrphanGCEnabled {
		t.Fatal("高資源或進階儲存功能預設應為關閉")
	}
	s.Notifications.TelegramBotToken = "tg-secret"
	s.Auth.OIDCEnabled = true
	s.Auth.OIDCIssuerURL = "https://idp.example.com/"
	s.Auth.OIDCClientID = "mycloud-client"
	s.Auth.OIDCClientSecret = "oidc-secret"
	s.Integrations.Aria2Secret = "aria2-secret"
	s.Storage.ExternalS3SecretKey = "s3-secret"
	s.Storage.AtRestEncryptionEnabled = true
	s.Storage.ReplicationEnabled = true

	if err := s.NormalizeAndValidate(); err != nil {
		t.Fatalf("合法進階設定驗證失敗: %v", err)
	}
	if s.Auth.OIDCIssuerURL != "https://idp.example.com" {
		t.Fatalf("OIDC Issuer URL 應去除尾端斜線，實際為 %s", s.Auth.OIDCIssuerURL)
	}
	masked := s.Masked()
	if masked.Notifications.TelegramBotToken != "" || !masked.Notifications.HasTelegramToken {
		t.Fatal("Telegram token 應被遮蔽")
	}
	if masked.Auth.OIDCClientSecret != "" || !masked.Auth.HasOIDCClientSecret {
		t.Fatal("OIDC client secret 應被遮蔽")
	}
	if masked.Integrations.Aria2Secret != "" || !masked.Integrations.HasAria2Secret {
		t.Fatal("Aria2 secret 應被遮蔽")
	}
	if masked.Storage.ExternalS3SecretKey != "" || !masked.Storage.HasExternalS3Secret {
		t.Fatal("External S3 secret 應被遮蔽")
	}
	pub := s.Public()
	if !pub.AtRestEncryptionEnabled || !pub.ReplicationEnabled || !pub.OIDCEnabled {
		t.Fatal("PublicSettings 應正確映射進階開關狀態")
	}
}
