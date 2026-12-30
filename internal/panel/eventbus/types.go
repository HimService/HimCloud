package eventbus

import "time"

// 標準 MyCloud Panel 領域事件主題常數。
const (
	TopicWildcard     = "*"
	TopicFileUploaded = "file.uploaded"
	TopicFileDeleted  = "file.deleted"
	TopicShareCreated = "share.created"
	TopicShareRevoked = "share.revoked"
	TopicUserLoggedIn = "user.logged_in"
)

// Event 代表一筆標準化的領域事件，供內部服務與外部插件共同訂閱。
type Event struct {
	ID         string         `json:"id"`
	Topic      string         `json:"topic"`
	ActorID    string         `json:"actor_id,omitempty"`
	ResourceID string         `json:"resource_id,omitempty"`
	Timestamp  time.Time      `json:"timestamp"`
	Payload    map[string]any `json:"payload,omitempty"`
}
