package model

import (
	"encoding/json"
	"time"
)

const (
	ChatRoleUser      = "user"
	ChatRoleAssistant = "assistant"
)

// ChatSession 是某个用户的一轮大模型对话
type ChatSession struct {
	ID        uint      `json:"id" gorm:"primaryKey"`
	UserID    uint      `json:"-" gorm:"index"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"index"`
}

const ChatCitationKb = "kb"

// ChatCitation 是联网搜索得到的一条网页，或 Kind 为 kb 时知识库命中的一个切片（Snippet 为回答时的内容快照）
type ChatCitation struct {
	Kind          string  `json:"kind,omitempty"`
	Title         string  `json:"title"`
	URL           string  `json:"url"`
	Snippet       string  `json:"snippet,omitempty"`
	KbID          uint    `json:"kbId,omitempty"`
	DocID         uint    `json:"docId,omitempty"`
	Version       int     `json:"version,omitempty"`
	ChunkID       uint    `json:"chunkId,omitempty"`
	TitlePath     string  `json:"titlePath,omitempty"`
	AppliesTo     string  `json:"appliesTo,omitempty"`
	EffectiveDate string  `json:"effectiveDate,omitempty"`
	Score         float64 `json:"score,omitempty"`
	ImageIDs      []uint  `json:"imageIds,omitempty"`
	// Images 为 ImageIDs 的签名地址，读取时生成，不保存
	Images []ChatImage `json:"images,omitempty"`
}

// ChatImage 为引用中的一张知识库图片；Path 为交给模型的稳定地址，URL 为带签名的访问地址
type ChatImage struct {
	ID   uint   `json:"id"`
	Path string `json:"path"`
	URL  string `json:"url"`
}

// ChatMessage 是对话中的一条消息。Reasoning 为模型的思考过程，普通对话模型留空。
// WebSearch、KbID、KbFilters 记在用户消息上，表示这一问是否开启了联网搜索、使用了哪个知识库；Citations 记在助手消息上
type ChatMessage struct {
	ID        uint            `json:"id" gorm:"primaryKey"`
	SessionID uint            `json:"sessionId" gorm:"index"`
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	Reasoning string          `json:"reasoning,omitempty"`
	WebSearch bool            `json:"webSearch,omitempty"`
	KbID      uint            `json:"kbId,omitempty"`
	KbFilters json.RawMessage `json:"kbFilters,omitempty" gorm:"type:text"`
	Citations []ChatCitation  `json:"citations,omitempty" gorm:"serializer:json"`
	CreatedAt time.Time       `json:"createdAt"`
}
