package knowledge

import (
	"time"

	"github.com/spf13/viper"
)

// Config 为 knowledge 配置段，零值字段使用默认值
type Config struct {
	StorageDir        string
	ImageSecret       string
	ImageURLTTL       time.Duration
	MaxMDBytes        int64
	MaxZipBytes       int64
	MaxUnzipBytes     int64
	MaxZipEntries     int
	MaxImageBytes     int64
	MaxImagesPerDoc   int
	EmbedBatch        int
	VisionConcurrency int
	Workers           int
	CollectionPrefix  string
	ESIndex           string
	KeepVersions      int
}

func LoadConfig(cfg *viper.Viper) Config {
	c := Config{}
	if cfg != nil {
		c = Config{
			StorageDir:        cfg.GetString("knowledge.storage_dir"),
			ImageSecret:       cfg.GetString("knowledge.image_secret"),
			ImageURLTTL:       cfg.GetDuration("knowledge.image_url_ttl"),
			MaxMDBytes:        cfg.GetInt64("knowledge.max_md_bytes"),
			MaxZipBytes:       cfg.GetInt64("knowledge.max_zip_bytes"),
			MaxUnzipBytes:     cfg.GetInt64("knowledge.max_unzip_bytes"),
			MaxZipEntries:     cfg.GetInt("knowledge.max_zip_entries"),
			MaxImageBytes:     cfg.GetInt64("knowledge.max_image_bytes"),
			MaxImagesPerDoc:   cfg.GetInt("knowledge.max_images_per_doc"),
			EmbedBatch:        cfg.GetInt("knowledge.embed_batch"),
			VisionConcurrency: cfg.GetInt("knowledge.vision_concurrency"),
			Workers:           cfg.GetInt("knowledge.workers"),
			CollectionPrefix:  cfg.GetString("knowledge.collection_prefix"),
			ESIndex:           cfg.GetString("knowledge.es_index"),
			KeepVersions:      cfg.GetInt("knowledge.keep_versions"),
		}
		if c.ImageSecret == "" {
			c.ImageSecret = cfg.GetString("jwt_secret")
		}
	}
	c.fillDefaults()
	return c
}

func (c *Config) fillDefaults() {
	setDefault(&c.StorageDir, "./data/knowledge")
	setDefault(&c.ImageURLTTL, 2*time.Hour)
	setDefault(&c.MaxMDBytes, 10<<20)
	setDefault(&c.MaxZipBytes, 100<<20)
	setDefault(&c.MaxUnzipBytes, 500<<20)
	setDefault(&c.MaxZipEntries, 2000)
	setDefault(&c.MaxImageBytes, 10<<20)
	setDefault(&c.MaxImagesPerDoc, 200)
	setDefault(&c.EmbedBatch, 10)
	setDefault(&c.VisionConcurrency, 3)
	setDefault(&c.Workers, 2)
	setDefault(&c.CollectionPrefix, "wike_kb_chunks")
	setDefault(&c.ESIndex, "wike_kb_chunks")
	setDefault(&c.KeepVersions, 5)
}

func setDefault[T comparable](p *T, v T) {
	var zero T
	if *p == zero {
		*p = v
	}
}
