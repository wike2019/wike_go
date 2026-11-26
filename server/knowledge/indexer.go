package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/model"
)

// embedText 为生成向量和重排序时使用的文字：带上文档标题和章节路径，短切片也能匹配到主题
func embedText(docTitle, titlePath, content string) string {
	var b strings.Builder
	if docTitle != "" {
		b.WriteString("文档：" + docTitle + "\n")
	}
	if titlePath != "" {
		b.WriteString("章节：" + titlePath + "\n")
	}
	b.WriteString(content)
	return b.String()
}

// checkEmbedding 校验当前嵌入模型与知识库绑定的一致，换了模型后向量不可比，需要重建知识库
func checkEmbedding(kb model.KbBase, cfg model.AIEmbeddingConfig) error {
	if !cfg.Configured() {
		return errors.New("请先在系统配置中启用嵌入模型")
	}
	if kb.EmbeddingModel != "" && kb.EmbeddingModel != cfg.Model {
		return fmt.Errorf("知识库使用的嵌入模型为 %s，当前系统配置为 %s，向量不可混用；请恢复配置，或新建知识库重新上传", kb.EmbeddingModel, cfg.Model)
	}
	if kb.Dimension > 0 && cfg.Dimensions > 0 && kb.Dimension != cfg.Dimensions {
		return fmt.Errorf("知识库的向量维度为 %d，当前嵌入模型配置为 %d；请恢复配置，或新建知识库重新上传", kb.Dimension, cfg.Dimensions)
	}
	return nil
}

// buildVersion 为后台任务：生成向量（未变化的切片复用上一版本的向量），写入 Milvus 和 ES，最后在事务中切换生效版本
func (s *Service) buildVersion(ctx context.Context, versionID uint) error {
	var version model.KbDocVersion
	if err := s.db.First(&version, versionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if version.Status != model.KbVersionBuilding {
		return nil
	}
	var doc model.KbDocument
	var kb model.KbBase
	if err := s.db.First(&doc, version.DocID).Error; err != nil {
		return ignoreMissing(err)
	}
	if err := s.db.First(&kb, version.KbID).Error; err != nil {
		return ignoreMissing(err)
	}
	aiCfg, err := s.aiConfig()
	if err != nil {
		return err
	}
	if err := checkEmbedding(kb, aiCfg.Embedding); err != nil {
		return permanent(err)
	}
	var chunks []model.KbChunk
	if err := s.db.Where("doc_id = ? AND version = ?", doc.ID, version.Version).Order("seq").Find(&chunks).Error; err != nil {
		return err
	}
	title := version.Metadata.Title

	// 上一生效版本中内容相同、且文档标题没变的切片直接复用向量
	reuse := map[string]uint{}
	if doc.ActiveVersion > 0 && doc.ActiveVersion != version.Version && kb.Dimension > 0 {
		var prev model.KbDocVersion
		if s.db.Where("doc_id = ? AND version = ?", doc.ID, doc.ActiveVersion).First(&prev).Error == nil && prev.Metadata.Title == title {
			var old []model.KbChunk
			if err := s.db.Select("id", "content_hash").Where("doc_id = ? AND version = ?", doc.ID, prev.Version).Find(&old).Error; err != nil {
				return err
			}
			for _, c := range old {
				reuse[c.ContentHash] = c.ID
			}
		}
	}
	var reuseIDs []uint
	for _, c := range chunks {
		if id, ok := reuse[c.ContentHash]; ok {
			reuseIDs = append(reuseIDs, id)
		}
	}
	oldVectors := map[uint][]float32{}
	if len(reuseIDs) > 0 {
		if oldVectors, err = s.milvus.vectors(ctx, kb.Dimension, reuseIDs); err != nil {
			return err
		}
	}
	vectors := make([][]float32, len(chunks))
	var inputs []string
	var inputIdx []int
	for i, c := range chunks {
		if v, ok := oldVectors[reuse[c.ContentHash]]; ok {
			vectors[i] = v
			continue
		}
		inputs = append(inputs, embedText(title, c.TitlePath, c.Content))
		inputIdx = append(inputIdx, i)
	}
	if len(inputs) > 0 {
		embedded, err := llm.EmbedBatch(ctx, aiCfg.Embedding, inputs, s.cfg.EmbedBatch)
		if err != nil {
			return fmt.Errorf("生成向量失败：%w", err)
		}
		for j, i := range inputIdx {
			vectors[i] = embedded[j]
		}
	}
	dim := kb.Dimension
	if len(vectors) > 0 {
		dim = len(vectors[0])
	}
	for _, v := range vectors {
		if len(v) != dim {
			return permanent(errors.New("向量维度不一致"))
		}
	}
	if kb.Dimension == 0 && dim > 0 {
		// 首次入库时绑定嵌入模型和维度，并发的另一次入库已绑定时以数据库为准
		res := s.db.Model(&model.KbBase{}).Where("id = ? AND dimension = 0", kb.ID).
			Updates(map[string]any{"dimension": dim, "embedding_model": aiCfg.Embedding.Model})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			if err := s.db.First(&kb, kb.ID).Error; err != nil {
				return err
			}
			if kb.Dimension != dim || kb.EmbeddingModel != aiCfg.Embedding.Model {
				return permanent(errors.New("知识库已绑定其他嵌入模型"))
			}
		}
		kb.Dimension, kb.EmbeddingModel = dim, aiCfg.Embedding.Model
	} else if dim != kb.Dimension {
		return permanent(fmt.Errorf("嵌入模型返回的向量维度为 %d，与知识库的 %d 不一致", dim, kb.Dimension))
	}

	meta := version.Metadata
	date := dateNumber(meta.EffectiveDate)
	rows := make([]vectorRow, len(chunks))
	docs := make([]textDoc, len(chunks))
	for i, c := range chunks {
		rows[i] = vectorRow{ChunkID: c.ID, KbID: kb.ID, DocID: doc.ID, Version: version.Version, ChunkType: c.ChunkType,
			Tags: meta.Tags, Category: meta.Category, AppliesTo: meta.AppliesTo, EffectiveDate: date, Custom: meta.Custom, Vector: vectors[i]}
		docs[i] = textDoc{ChunkID: c.ID, KbID: kb.ID, DocID: doc.ID, Version: version.Version, ChunkType: c.ChunkType,
			DocTitle: title, TitlePath: c.TitlePath, Content: c.Content, Tags: meta.Tags, Category: meta.Category,
			AppliesTo: meta.AppliesTo, EffectiveDate: meta.EffectiveDate, Custom: meta.Custom}
	}
	if err := s.milvus.upsert(ctx, dim, rows); err != nil {
		return err
	}
	if s.es != nil {
		if err := s.es.bulkIndex(ctx, docs); err != nil {
			return err
		}
	}
	return s.activate(kb, doc.ID, version)
}

func ignoreMissing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}

// activate 在事务中把新版本设为生效，旧版本改为归档并登记清理其索引；此后检索只返回新版本
func (s *Service) activate(kb model.KbBase, docID uint, version model.KbDocVersion) error {
	var oldVersion int
	now := time.Now()
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var doc model.KbDocument
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&doc, docID).Error; err != nil {
			return err
		}
		if doc.BuildingVersion != version.Version {
			return nil
		}
		oldVersion = doc.ActiveVersion
		var images int64
		if err := tx.Model(&model.KbChunk{}).Where("doc_id = ? AND version = ? AND chunk_type = ?", docID, version.Version, model.KbChunkImage).
			Count(&images).Error; err != nil {
			return err
		}
		applyMetadata(&doc, version.Metadata)
		doc.ActiveVersion, doc.BuildingVersion, doc.Status, doc.Error = version.Version, 0, model.KbDocActive, ""
		doc.ChunkCount, doc.ImageCount, doc.Size, doc.UpdatedBy = version.ChunkCount, int(images), version.Size, version.CreatedBy
		if err := tx.Model(&doc).Select("active_version", "building_version", "status", "error", "title", "author", "tags",
			"category", "applies_to", "effective_date", "chunk_count", "image_count", "size", "updated_by").Updates(&doc).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.KbDocVersion{}).Where("id = ?", version.ID).
			Updates(map[string]any{"status": model.KbVersionActive, "error": "", "activated_at": now}).Error; err != nil {
			return err
		}
		if oldVersion > 0 && oldVersion != version.Version {
			if err := tx.Model(&model.KbDocVersion{}).Where("doc_id = ? AND version = ?", docID, oldVersion).
				Update("status", model.KbVersionArchived).Error; err != nil {
				return err
			}
			payload := fmt.Sprintf("%d:%d:%d", docID, oldVersion, kb.Dimension)
			if err := s.enqueue(tx, model.KbTaskDeleteVersion, kb.ID, docID, payload); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return ignoreMissing(err)
	}
	s.notify()
	s.pruneVersions(docID)
	return nil
}

// pruneVersions 只保留最近 KeepVersions 个版本的记录和正文
func (s *Service) pruneVersions(docID uint) {
	var versions []model.KbDocVersion
	if err := s.db.Where("doc_id = ? AND status IN ?", docID, []string{model.KbVersionArchived, model.KbVersionFailed}).
		Order("version DESC").Find(&versions).Error; err != nil {
		return
	}
	keep := max(s.cfg.KeepVersions-1, 0)
	if len(versions) <= keep {
		return
	}
	for _, v := range versions[keep:] {
		err := s.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("owner_type = ? AND owner_id = ?", model.KbImageOwnerVersion, v.ID).Delete(&model.KbImageRef{}).Error; err != nil {
				return err
			}
			if err := tx.Where("doc_id = ? AND version = ?", docID, v.Version).Delete(&model.KbChunk{}).Error; err != nil {
				return err
			}
			return tx.Delete(&model.KbDocVersion{}, v.ID).Error
		})
		if err == nil {
			s.deleteBodyIfUnused(v.BodyKey)
		}
	}
}

// failVersion 标记版本建索引失败；文档还没有生效版本时文档也标为失败
func (s *Service) failVersion(versionID uint, msg string) {
	var version model.KbDocVersion
	if s.db.First(&version, versionID).Error != nil {
		return
	}
	_ = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&version).Updates(map[string]any{"status": model.KbVersionFailed, "error": msg}).Error; err != nil {
			return err
		}
		updates := map[string]any{"building_version": 0}
		var doc model.KbDocument
		if err := tx.First(&doc, version.DocID).Error; err != nil {
			return err
		}
		if doc.BuildingVersion != version.Version {
			return nil
		}
		if doc.ActiveVersion == 0 {
			updates["status"], updates["error"] = model.KbDocFailed, msg
		} else {
			updates["error"] = fmt.Sprintf("版本 %d 建索引失败：%s", version.Version, msg)
		}
		return tx.Model(&doc).Updates(updates).Error
	})
}

func parsePayload(payload string, n int) ([]uint, error) {
	parts := strings.Split(payload, ":")
	if len(parts) != n {
		return nil, permanent(fmt.Errorf("任务参数无效：%s", payload))
	}
	out := make([]uint, n)
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil, permanent(fmt.Errorf("任务参数无效：%s", payload))
		}
		out[i] = uint(v)
	}
	return out, nil
}

// purgeVersionIndex 删除旧版本在 Milvus、ES 中的数据和它的切片行；payload 为 docID:version:dim
func (s *Service) purgeVersionIndex(ctx context.Context, task model.KbTask) error {
	p, err := parsePayload(task.Payload, 3)
	if err != nil {
		return err
	}
	docID, version, dim := p[0], p[1], int(p[2])
	if dim > 0 {
		if err := s.milvus.deleteWhere(ctx, dim, fmt.Sprintf("doc_id == %d and version == %d", docID, version)); err != nil {
			return err
		}
	}
	if s.es != nil {
		if err := s.es.deleteWhere(ctx, []map[string]any{termQ("doc_id", docID), termQ("version", version)}); err != nil {
			return err
		}
	}
	return s.db.Where("doc_id = ? AND version = ?", docID, version).Delete(&model.KbChunk{}).Error
}

// purgeDoc 删除文档的全部索引、切片、版本和正文；文档行已在删除请求中删除，payload 为 dim
func (s *Service) purgeDoc(ctx context.Context, task model.KbTask) error {
	p, err := parsePayload(task.Payload, 1)
	if err != nil {
		return err
	}
	docID, dim := task.RefID, int(p[0])
	if dim > 0 {
		if err := s.milvus.deleteWhere(ctx, dim, fmt.Sprintf("doc_id == %d", docID)); err != nil {
			return err
		}
	}
	if s.es != nil {
		if err := s.es.deleteWhere(ctx, []map[string]any{termQ("doc_id", docID)}); err != nil {
			return err
		}
	}
	var versions []model.KbDocVersion
	if err := s.db.Select("id", "body_key").Where("doc_id = ?", docID).Find(&versions).Error; err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		ids := make([]uint, 0, len(versions))
		for _, v := range versions {
			ids = append(ids, v.ID)
		}
		if len(ids) > 0 {
			if err := tx.Where("owner_type = ? AND owner_id IN ?", model.KbImageOwnerVersion, ids).Delete(&model.KbImageRef{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("doc_id = ?", docID).Delete(&model.KbChunk{}).Error; err != nil {
			return err
		}
		return tx.Where("doc_id = ?", docID).Delete(&model.KbDocVersion{}).Error
	})
	if err != nil {
		return err
	}
	for _, v := range versions {
		s.deleteBodyIfUnused(v.BodyKey)
	}
	return nil
}

// purgeKb 删除知识库的全部数据；知识库行已在删除请求中删除，payload 为 dim
func (s *Service) purgeKb(ctx context.Context, task model.KbTask) error {
	p, err := parsePayload(task.Payload, 1)
	if err != nil {
		return err
	}
	kbID, dim := task.RefID, int(p[0])
	if dim > 0 {
		if err := s.milvus.deleteWhere(ctx, dim, fmt.Sprintf("kb_id == %d", kbID)); err != nil {
			return err
		}
	}
	if s.es != nil {
		if err := s.es.deleteWhere(ctx, []map[string]any{termQ("kb_id", kbID)}); err != nil {
			return err
		}
	}
	var uploads []model.KbUpload
	if err := s.db.Where("kb_id = ?", kbID).Find(&uploads).Error; err != nil {
		return err
	}
	for _, up := range uploads {
		if err := s.discardUpload(up); err != nil {
			return err
		}
	}
	var versions []model.KbDocVersion
	if err := s.db.Select("id", "body_key").Where("kb_id = ?", kbID).Find(&versions).Error; err != nil {
		return err
	}
	var images []model.KbImage
	if err := s.db.Select("id", "storage_key").Where("kb_id = ?", kbID).Find(&images).Error; err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		imageIDs := make([]uint, 0, len(images))
		for _, img := range images {
			imageIDs = append(imageIDs, img.ID)
		}
		if len(imageIDs) > 0 {
			if err := tx.Where("image_id IN ?", imageIDs).Delete(&model.KbImageRef{}).Error; err != nil {
				return err
			}
		}
		for _, m := range []any{&model.KbChunk{}, &model.KbDocVersion{}, &model.KbDocument{}, &model.KbImage{}} {
			if err := tx.Where("kb_id = ?", kbID).Delete(m).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, v := range versions {
		_ = s.store.Delete(v.BodyKey)
	}
	for _, img := range images {
		_ = s.store.Delete(img.StorageKey)
	}
	return nil
}

func termQ(field string, value any) map[string]any {
	return map[string]any{"term": map[string]any{field: value}}
}
