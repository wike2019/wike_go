package knowledge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/spf13/viper"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/wike2019/server/model"
)

// TestLiveVision 用 core.db 中嵌入模型的地址和密钥调用视觉模型描述文档中的图片，
// 运行：KB_LIVE_VISION=qwen-vl-max go test ./knowledge -run TestLiveVision -v
func TestLiveVision(t *testing.T) {
	visionModel := os.Getenv("KB_LIVE_VISION")
	if visionModel == "" {
		t.Skip("设置 KB_LIVE_VISION=模型名 才调用真实视觉模型")
	}
	realCore, err := gorm.Open(sqlite.Open("file:../db/core.db?mode=ro"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	ai, err := model.LoadAIConfig(realCore)
	if err != nil || !ai.Embedding.Configured() {
		t.Skipf("core.db 中没有配置嵌入模型: %v", err)
	}
	ai.Vision = model.AIModelConfig{BaseURL: ai.Embedding.BaseURL, APIKey: ai.Embedding.APIKey, Model: visionModel}
	biz, core := openTestDB(t, "biz.db"), openTestDB(t, "core.db")
	model.MigrateKnowledge(biz)
	model.Migrate(core)
	raw, _ := json.Marshal(ai)
	core.Create(&model.Setting{Key: model.SettingAI, Value: string(raw)})
	v := viper.New()
	v.SetConfigFile("../config.yaml")
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	v.Set("knowledge.storage_dir", t.TempDir())
	s, err := newService(biz, core, v, nil)
	if err != nil {
		t.Fatal(err)
	}

	admin := Actor{UserID: 1, Admin: true}
	kb, _ := s.CreateBase(admin, BaseInput{Name: "vision"})
	md := "# 季度销售\n\n下图是各季度销售额柱状图：\n\n![](data:image/png;base64," + base64.StdEncoding.EncodeToString(barChart()) + ")\n"
	_, items := upload(t, s, admin, kb.ID, 0, "销售.md", []byte(md))
	if items[0].Status != model.KbDraftOK {
		t.Fatalf("%s %s", items[0].Status, items[0].Message)
	}
	var img model.KbImage
	s.db.First(&img)
	t.Logf("status=%s summary=%q\ndescription=%s\nerror=%s", img.Status, img.Summary, img.Description, img.Error)
	if img.Status != model.KbImageOK || img.Summary == "" {
		t.Fatal("视觉描述失败")
	}
	var item model.KbDraftItem
	s.db.First(&item, items[0].ID)
	for _, c := range item.Chunks {
		t.Logf("chunk %s: %s", c.ChunkType, strings.ReplaceAll(c.Content, "\n", " / "))
	}
}

func barChart() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 240, 160))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < 160; y++ {
		for x := 0; x < 240; x++ {
			n := uint8(245 + r.Intn(10))
			img.Set(x, y, color.RGBA{n, n, n, 255})
		}
	}
	colors := []color.RGBA{{220, 60, 60, 255}, {60, 140, 220, 255}, {60, 180, 90, 255}, {240, 170, 40, 255}}
	for i, h := range []int{40, 80, 120, 100} {
		for x := 20 + i*55; x < 55+i*55; x++ {
			for y := 150 - h; y < 150; y++ {
				img.Set(x, y, colors[i])
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
