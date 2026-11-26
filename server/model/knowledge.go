package model

import (
	"time"

	"gorm.io/gorm"
)

// 知识库相关的表都在业务 MySQL（kernel.BizDb）中

const (
	KbVisibilityPrivate = "private" // 仅创建人和超级管理员可见
	KbVisibilityPublic  = "public"  // 所有登录用户可用于问答，管理仍限创建人和超级管理员
)

// KbBase 为一个知识库。EmbeddingModel 和 Dimension 在首次入库时确定，之后系统换用其他嵌入模型时该库需重建
type KbBase struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	Name           string     `gorm:"size:64;not null" json:"name"`
	Description    string     `gorm:"size:500" json:"description"`
	Visibility     string     `gorm:"size:16;not null" json:"visibility"`
	CreatedBy      uint       `gorm:"index;not null" json:"createdBy"`
	EmbeddingModel string     `gorm:"size:128" json:"embeddingModel"`
	Dimension      int        `json:"dimension"`
	Settings       KbSettings `gorm:"serializer:json;type:text" json:"settings"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// KbSettings 为知识库的切片与检索参数，分数阈值均为 0-1
type KbSettings struct {
	ChunkMaxChars    int     `json:"chunkMaxChars"`    // 单个切片的最大字符数
	ChunkOverlap     int     `json:"chunkOverlap"`     // 同一章节内相邻切片的重叠字符数
	SplitLevel       int     `json:"splitLevel"`       // 按几级及以上标题切分章节
	VectorTopK       int     `json:"vectorTopK"`       // 向量召回条数
	TextTopK         int     `json:"textTopK"`         // 全文召回条数
	VectorWeight     float64 `json:"vectorWeight"`     // RRF 融合时向量召回的权重
	TextWeight       float64 `json:"textWeight"`       // RRF 融合时全文召回的权重
	VectorMinScore   float64 `json:"vectorMinScore"`   // 向量相似度低于此值的召回结果丢弃
	TextMinMatch     int     `json:"textMinMatch"`     // 全文召回要求命中的查询词比例（百分比）
	RerankEnabled    bool    `json:"rerankEnabled"`    // 已配置重排序模型时是否使用
	RerankMinScore   float64 `json:"rerankMinScore"`   // 重排序分数低于此值的结果丢弃
	RelativeRatio    float64 `json:"relativeRatio"`    // 低于最高分乘以此比例的结果丢弃，0 为不启用
	FallbackMinScore float64 `json:"fallbackMinScore"` // 重排序不可用时，向量相似度低于此值的结果丢弃
	TopN             int     `json:"topN"`             // 最终交给模型的切片数上限
	MaxContextChars  int     `json:"maxContextChars"`  // 交给模型的资料总字符数上限
	StrictMode       bool    `json:"strictMode"`       // 没有命中资料时直接回复未找到，不调用模型
	ImageEnabled     bool    `json:"imageEnabled"`     // 是否用视觉模型把文档中的图片转成文字
}

func DefaultKbSettings() KbSettings {
	return KbSettings{
		ChunkMaxChars:    800,
		ChunkOverlap:     100,
		SplitLevel:       3,
		VectorTopK:       30,
		TextTopK:         30,
		VectorWeight:     1,
		TextWeight:       1,
		VectorMinScore:   0.3,
		TextMinMatch:     30,
		RerankEnabled:    true,
		RerankMinScore:   0.35,
		RelativeRatio:    0.5,
		FallbackMinScore: 0.5,
		TopN:             5,
		MaxContextChars:  6000,
		StrictMode:       true,
		ImageEnabled:     true,
	}
}

// KbMetadata 为文档元数据，固定字段之外的自定义字段放在 Custom
type KbMetadata struct {
	Title         string            `json:"title"`
	Author        string            `json:"author"`
	Tags          []string          `json:"tags"`
	Category      string            `json:"category"`
	Summary       string            `json:"summary"`
	SourceURL     string            `json:"sourceUrl"`
	AppliesTo     string            `json:"appliesTo"`
	EffectiveDate string            `json:"effectiveDate"` // YYYY-MM-DD
	Custom        map[string]string `json:"custom"`
}

const (
	KbDocBuilding = "building" // 首个版本还在建索引，尚不可检索
	KbDocActive   = "active"
	KbDocFailed   = "failed" // 首个版本建索引失败
)

// KbDocument 为知识库中的一篇文档。DocKey 为规范化后的文件名或 zip 内相对路径，同一知识库内唯一；
// ActiveVersion 为当前生效的版本，检索只返回该版本的切片；元数据字段冗余自生效版本，用于列表展示和筛选
type KbDocument struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	KbID            uint      `gorm:"not null;uniqueIndex:uk_kb_doc_key,priority:1" json:"kbId"`
	DocKey          string    `gorm:"size:255;not null;uniqueIndex:uk_kb_doc_key,priority:2" json:"docKey"`
	Name            string    `gorm:"size:255;not null" json:"name"`
	Title           string    `gorm:"size:255" json:"title"`
	Author          string    `gorm:"size:64" json:"author"`
	Tags            []string  `gorm:"serializer:json;type:text" json:"tags"`
	Category        string    `gorm:"size:64;index" json:"category"`
	AppliesTo       string    `gorm:"size:64" json:"appliesTo"`
	EffectiveDate   string    `gorm:"size:10" json:"effectiveDate"`
	ActiveVersion   int       `json:"activeVersion"`
	BuildingVersion int       `json:"buildingVersion"`
	Status          string    `gorm:"size:16;not null" json:"status"`
	Error           string    `gorm:"size:500" json:"error"`
	Enabled         bool      `gorm:"not null" json:"enabled"`
	ChunkCount      int       `json:"chunkCount"`
	ImageCount      int       `json:"imageCount"`
	Size            int64     `json:"size"`
	CreatedBy       uint      `json:"createdBy"`
	UpdatedBy       uint      `json:"updatedBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

const (
	KbVersionBuilding = "building"
	KbVersionActive   = "active"
	KbVersionArchived = "archived"
	KbVersionFailed   = "failed"
)

// KbImageLink 记录文档中一处图片引用解析的结果；ImageID 为 0 表示图片缺失、过小或无法读取，Reason 为原因
type KbImageLink struct {
	Dest    string `json:"dest"`
	Alt     string `json:"alt"`
	Line    int    `json:"line"`
	ImageID uint   `json:"imageId"`
	Reason  string `json:"reason,omitempty"`
}

// KbDocVersion 为文档的一个版本。BodyKey 指向规范化后的正文（已去掉 front matter），用于原文预览和按新元数据重建
type KbDocVersion struct {
	ID          uint          `gorm:"primaryKey" json:"id"`
	KbID        uint          `gorm:"index;not null" json:"kbId"`
	DocID       uint          `gorm:"not null;uniqueIndex:uk_doc_version,priority:1" json:"docId"`
	Version     int           `gorm:"not null;uniqueIndex:uk_doc_version,priority:2" json:"version"`
	Status      string        `gorm:"size:16;not null" json:"status"`
	Error       string        `gorm:"size:500" json:"error"`
	Source      string        `gorm:"size:16" json:"source"` // upload 或 metadata（只改元数据）
	FileName    string        `gorm:"size:255" json:"fileName"`
	ContentHash string        `gorm:"size:64;index" json:"contentHash"`
	MetaHash    string        `gorm:"size:64" json:"metaHash"`
	Metadata    KbMetadata    `gorm:"serializer:json;type:text" json:"metadata"`
	BodyKey     string        `gorm:"size:255" json:"-"`
	Images      []KbImageLink `gorm:"serializer:json;type:mediumtext" json:"images"`
	Size        int64         `json:"size"`
	ChunkCount  int           `json:"chunkCount"`
	CreatedBy   uint          `json:"createdBy"`
	CreatedAt   time.Time     `json:"createdAt"`
	ActivatedAt *time.Time    `json:"activatedAt"`
}

const (
	KbChunkText    = "text"
	KbChunkImage   = "image"
	KbChunkSummary = "summary"
)

// KbChunk 为某个版本的一个切片，ID 同时是 Milvus 和 ES 中的主键；每个版本的切片都是新行
type KbChunk struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	KbID        uint   `gorm:"index;not null" json:"kbId"`
	DocID       uint   `gorm:"not null;index:idx_chunk_doc_version,priority:1" json:"docId"`
	Version     int    `gorm:"not null;index:idx_chunk_doc_version,priority:2" json:"version"`
	Seq         int    `json:"seq"`
	ChunkType   string `gorm:"size:16;not null" json:"chunkType"`
	TitlePath   string `gorm:"size:500" json:"titlePath"`
	Content     string `gorm:"type:mediumtext" json:"content"`
	ContentHash string `gorm:"size:64" json:"contentHash"`
	ImageID     uint   `json:"imageId"`
	LineStart   int    `json:"lineStart"`
	LineEnd     int    `json:"lineEnd"`
	CharCount   int    `json:"charCount"`
	Enabled     bool   `gorm:"not null" json:"enabled"`
}

const (
	KbImagePending = "pending"
	KbImageOK      = "ok"
	KbImageFailed  = "failed"
	KbImageSkipped = "skipped" // 知识库关闭了图片识别，或未配置视觉模型
)

// KbImage 为知识库中的一张图片，同一知识库内按内容哈希去重；Description 为视觉模型生成（或人工修改）的文字
type KbImage struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	KbID        uint      `gorm:"not null;uniqueIndex:uk_kb_image_hash,priority:1" json:"kbId"`
	ContentHash string    `gorm:"size:64;not null;uniqueIndex:uk_kb_image_hash,priority:2;index" json:"contentHash"`
	StorageKey  string    `gorm:"size:255;not null" json:"-"`
	Mime        string    `gorm:"size:32" json:"mime"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Size        int64     `json:"size"`
	Summary     string    `gorm:"size:200" json:"summary"`
	Description string    `gorm:"type:text" json:"description"`
	Status      string    `gorm:"size:16;not null" json:"status"`
	Error       string    `gorm:"size:500" json:"error"`
	Manual      bool      `json:"manual"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

const (
	KbImageOwnerVersion = "version"
	KbImageOwnerDraft   = "draft"
)

// KbImageRef 记录图片被哪个版本或草稿引用，没有引用的图片由后台清理
type KbImageRef struct {
	ImageID   uint   `gorm:"primaryKey"`
	OwnerType string `gorm:"primaryKey;size:16"`
	OwnerID   uint   `gorm:"primaryKey;index"`
}

const (
	KbUploadParsing   = "parsing"
	KbUploadReady     = "ready"
	KbUploadFailed    = "failed"
	KbUploadConfirmed = "confirmed"
)

// KbChunkOptions 为一次上传使用的切片参数，预览时可调整后重新切片
type KbChunkOptions struct {
	MaxChars   int `json:"maxChars"`
	Overlap    int `json:"overlap"`
	SplitLevel int `json:"splitLevel"`
}

// KbUpload 为一次上传（单个 md 或一个 zip），解析结果在 KbDraftItem 中，确认后才写入文档。
// DocID 不为 0 时为给该文档上传新版本
type KbUpload struct {
	ID         uint           `gorm:"primaryKey" json:"id"`
	KbID       uint           `gorm:"index;not null" json:"kbId"`
	DocID      uint           `json:"docId"`
	FileName   string         `gorm:"size:255;not null" json:"fileName"`
	StorageKey string         `gorm:"size:255" json:"-"`
	Size       int64          `json:"size"`
	Status     string         `gorm:"size:16;not null" json:"status"`
	Error      string         `gorm:"size:500" json:"error"`
	Options    KbChunkOptions `gorm:"serializer:json;type:text" json:"options"`
	Note       string         `gorm:"size:200" json:"note"`
	CreatedBy  uint           `gorm:"index" json:"createdBy"`
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
}

const (
	KbDraftOK               = "ok"
	KbDraftDuplicateName    = "duplicate_name"    // 知识库中已有同名文档，需通过「上传新版本」更新
	KbDraftDuplicateContent = "duplicate_content" // 知识库中已有内容相同的文档
	KbDraftUnchanged        = "unchanged"         // 新版本与当前版本的内容和元数据都相同
	KbDraftInvalid          = "invalid"           // 编码错误、元数据不合法等
	KbDraftFailed           = "failed"            // 解析失败
)

// KbDraftChunk 为预览中的一个切片，确认后写入 KbChunk
type KbDraftChunk struct {
	Seq         int    `json:"seq"`
	ChunkType   string `json:"chunkType"`
	TitlePath   string `json:"titlePath"`
	Content     string `json:"content"`
	ContentHash string `json:"contentHash"`
	ImageID     uint   `json:"imageId"`
	LineStart   int    `json:"lineStart"`
	LineEnd     int    `json:"lineEnd"`
	CharCount   int    `json:"charCount"`
	Oversize    bool   `json:"oversize"`
}

// KbDraftItem 为上传中的一个 md 文件的解析结果
type KbDraftItem struct {
	ID          uint              `gorm:"primaryKey" json:"id"`
	UploadID    uint              `gorm:"index;not null" json:"uploadId"`
	Path        string            `gorm:"size:255;not null" json:"path"`
	DocKey      string            `gorm:"size:255;not null" json:"docKey"`
	Status      string            `gorm:"size:32;not null" json:"status"`
	Message     string            `gorm:"size:500" json:"message"`
	ExistingDoc uint              `json:"existingDoc"` // 重复时为已存在的文档
	Metadata    KbMetadata        `gorm:"serializer:json;type:text" json:"metadata"`
	MetaErrors  map[string]string `gorm:"serializer:json;type:text" json:"metaErrors"`
	ContentHash string            `gorm:"size:64" json:"contentHash"`
	MetaHash    string            `gorm:"size:64" json:"metaHash"`
	BodyKey     string            `gorm:"size:255" json:"-"`
	Size        int64             `json:"size"`
	Chunks      []KbDraftChunk    `gorm:"serializer:json;type:longtext" json:"-"`
	Images      []KbImageLink     `gorm:"serializer:json;type:mediumtext" json:"images"`
	Warnings    []string          `gorm:"serializer:json;type:text" json:"warnings"`
	ChunkCount  int               `json:"chunkCount"`
	DocID       uint              `json:"docId"` // 确认入库后的文档
	Confirmed   bool              `json:"confirmed"`
}

const (
	KbTaskParseUpload   = "parse_upload"
	KbTaskBuildVersion  = "build_version"
	KbTaskDeleteVersion = "delete_version"
	KbTaskDeleteDoc     = "delete_doc"
	KbTaskDeleteKb      = "delete_kb"
)

const (
	KbTaskPending = "pending"
	KbTaskRunning = "running"
	KbTaskDone    = "done"
	KbTaskFailed  = "failed"
)

// KbTask 为后台任务，RefID 按类型分别为上传、版本、文档或知识库的 ID；LockedUntil 过期的运行中任务会被重新领取
type KbTask struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	Type        string     `gorm:"size:32;not null" json:"type"`
	KbID        uint       `gorm:"index" json:"kbId"`
	RefID       uint       `json:"refId"`
	Payload     string     `gorm:"type:text" json:"payload"`
	Status      string     `gorm:"size:16;not null;index:idx_kb_task_status,priority:1" json:"status"`
	RunAt       time.Time  `gorm:"index:idx_kb_task_status,priority:2" json:"runAt"`
	Attempts    int        `json:"attempts"`
	Error       string     `gorm:"size:500" json:"error"`
	LockedUntil *time.Time `json:"lockedUntil"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// KbQueryLog 记录每次检索，用于统计无答案率和调参
type KbQueryLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	KbID      uint      `gorm:"index" json:"kbId"`
	UserID    uint      `json:"userId"`
	Source    string    `gorm:"size:16" json:"source"` // chat 或 test
	Query     string    `gorm:"type:text" json:"query"`
	HitCount  int       `json:"hitCount"`
	TopScore  float64   `json:"topScore"`
	Degraded  string    `gorm:"size:200" json:"degraded"`
	CostMs    int64     `json:"costMs"`
	CreatedAt time.Time `gorm:"index" json:"createdAt"`
}

func MigrateKnowledge(db *gorm.DB) error {
	return db.AutoMigrate(&KbBase{}, &KbDocument{}, &KbDocVersion{}, &KbChunk{}, &KbImage{}, &KbImageRef{},
		&KbUpload{}, &KbDraftItem{}, &KbTask{}, &KbQueryLog{})
}
