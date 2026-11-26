package knowledge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"

	"go.uber.org/zap"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/llm"
	"github.com/wike2019/server/model"
)

// UploadInput 为一次上传；DocID 不为 0 时为给该文档上传新版本
type UploadInput struct {
	KbID     uint
	DocID    uint
	FileName string
	Body     io.Reader
	Options  model.KbChunkOptions
	Note     string
}

// CreateUpload 保存上传的文件并登记解析任务，解析完成前 upload 状态为 parsing
func (s *Service) CreateUpload(a Actor, in UploadInput) (model.KbUpload, error) {
	if err := s.Available(); err != nil {
		return model.KbUpload{}, err
	}
	kb, err := s.ManagedBase(a, in.KbID)
	if err != nil {
		return model.KbUpload{}, err
	}
	name := norm.NFC.String(path.Base(strings.ReplaceAll(strings.TrimSpace(in.FileName), "\\", "/")))
	ext := strings.ToLower(path.Ext(name))
	var limit int64
	switch {
	case mdExts[ext]:
		limit = s.cfg.MaxMDBytes
	case ext == ".zip":
		limit = s.cfg.MaxZipBytes
	default:
		return model.KbUpload{}, errors.New("只支持上传 .md 文件，或包含 md 和图片的 .zip 压缩包")
	}
	if runeLen(name) > 200 {
		return model.KbUpload{}, errors.New("文件名不能超过200个字符")
	}
	if in.DocID != 0 {
		doc, err := s.managedDoc(a, in.DocID)
		if err != nil {
			return model.KbUpload{}, err
		}
		if doc.KbID != kb.ID {
			return model.KbUpload{}, ErrNotFound
		}
		if doc.BuildingVersion != 0 {
			return model.KbUpload{}, errors.New("该文档有版本正在建索引，请稍后再上传新版本")
		}
	}
	key, size, err := s.store.PutReader("uploads", in.Body, ext, limit)
	if errors.Is(err, ErrTooLarge) {
		return model.KbUpload{}, fmt.Errorf("文件超过%dMB", limit>>20)
	}
	if err != nil {
		return model.KbUpload{}, err
	}
	if size == 0 {
		_ = s.store.Delete(key)
		return model.KbUpload{}, errors.New("文件内容为空")
	}
	opts := in.Options
	if opts == (model.KbChunkOptions{}) {
		opts = model.KbChunkOptions{MaxChars: kb.Settings.ChunkMaxChars, Overlap: kb.Settings.ChunkOverlap, SplitLevel: kb.Settings.SplitLevel}
	}
	up := model.KbUpload{KbID: kb.ID, DocID: in.DocID, FileName: name, StorageKey: key, Size: size,
		Status: model.KbUploadParsing, Options: normalizeChunkOptions(opts), Note: truncate(oneLine(in.Note), 190), CreatedBy: a.UserID}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&up).Error; err != nil {
			return err
		}
		return s.enqueue(tx, model.KbTaskParseUpload, kb.ID, up.ID, "")
	})
	if err != nil {
		_ = s.store.Delete(key)
		return model.KbUpload{}, err
	}
	s.notify()
	return up, nil
}

// Upload 返回上传及其解析结果
func (s *Service) Upload(a Actor, id uint) (model.KbUpload, []model.KbDraftItem, error) {
	var up model.KbUpload
	if err := s.db.First(&up, id).Error; err != nil {
		return up, nil, notFound(err)
	}
	if _, err := s.ManagedBase(a, up.KbID); err != nil {
		return up, nil, err
	}
	items := []model.KbDraftItem{}
	err := s.db.Omit("chunks").Where("upload_id = ?", id).Order("id").Find(&items).Error
	return up, items, err
}

// DraftItem 返回草稿中的一个文件，含切片
func (s *Service) DraftItem(a Actor, uploadID, itemID uint) (model.KbUpload, model.KbDraftItem, error) {
	var up model.KbUpload
	var item model.KbDraftItem
	if err := s.db.First(&up, uploadID).Error; err != nil {
		return up, item, notFound(err)
	}
	if _, err := s.ManagedBase(a, up.KbID); err != nil {
		return up, item, err
	}
	if err := s.db.Where("id = ? AND upload_id = ?", itemID, uploadID).First(&item).Error; err != nil {
		return up, item, notFound(err)
	}
	return up, item, nil
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// Rechunk 按新的切片参数重新解析上传；图片识别结果已缓存，不会重复调用视觉模型
func (s *Service) Rechunk(a Actor, uploadID uint, opts model.KbChunkOptions) error {
	up, _, err := s.Upload(a, uploadID)
	if err != nil {
		return err
	}
	if up.Status == model.KbUploadConfirmed {
		return errors.New("该上传已确认入库")
	}
	if up.Status == model.KbUploadParsing {
		return errors.New("正在解析，请稍后")
	}
	if opts != (model.KbChunkOptions{}) {
		up.Options = normalizeChunkOptions(opts)
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		up.Status, up.Error = model.KbUploadParsing, ""
		if err := tx.Model(&up).Select("status", "error", "options").Updates(&up).Error; err != nil {
			return err
		}
		return s.enqueue(tx, model.KbTaskParseUpload, up.KbID, up.ID, "")
	})
	if err == nil {
		s.notify()
	}
	return err
}

// DiscardUpload 取消上传并删除草稿
func (s *Service) DiscardUpload(a Actor, uploadID uint) error {
	up, _, err := s.Upload(a, uploadID)
	if err != nil {
		return err
	}
	if up.Status == model.KbUploadParsing {
		return errors.New("正在解析，请稍后再取消")
	}
	return s.discardUpload(up)
}

func (s *Service) discardUpload(up model.KbUpload) error {
	var items []model.KbDraftItem
	if err := s.db.Select("id", "body_key", "confirmed").Where("upload_id = ?", up.ID).Find(&items).Error; err != nil {
		return err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		ids := make([]uint, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.ID)
		}
		if len(ids) > 0 {
			if err := tx.Where("owner_type = ? AND owner_id IN ?", model.KbImageOwnerDraft, ids).Delete(&model.KbImageRef{}).Error; err != nil {
				return err
			}
			if err := tx.Where("upload_id = ?", up.ID).Delete(&model.KbDraftItem{}).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.KbUpload{}, up.ID).Error
	})
	if err != nil {
		return err
	}
	for _, it := range items {
		if !it.Confirmed {
			s.deleteBodyIfUnused(it.BodyKey)
		}
	}
	return s.store.Delete(up.StorageKey)
}

// deleteBodyIfUnused 只删除没有任何版本或草稿再引用的正文文件；只改元数据的新版本与旧版本共用正文
func (s *Service) deleteBodyIfUnused(key string) {
	if key == "" {
		return
	}
	var n1, n2 int64
	s.db.Model(&model.KbDocVersion{}).Where("body_key = ?", key).Count(&n1)
	s.db.Model(&model.KbDraftItem{}).Where("body_key = ?", key).Count(&n2)
	if n1+n2 == 0 {
		_ = s.store.Delete(key)
	}
}

// parseUpload 为后台任务：解压、解析每个 md、处理图片、切片并检查重复，结果写入草稿
func (s *Service) parseUpload(ctx context.Context, uploadID uint) error {
	var up model.KbUpload
	if err := s.db.First(&up, uploadID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if up.Status != model.KbUploadParsing {
		return nil
	}
	var kb model.KbBase
	if err := s.db.First(&kb, up.KbID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	fail := func(msg string) error {
		return s.db.Model(&up).Updates(map[string]any{"status": model.KbUploadFailed, "error": truncate(msg, 480)}).Error
	}
	arc, err := s.openUpload(up)
	if err != nil {
		return fail(err.Error())
	}
	var target *model.KbDocument
	var targetVersion *model.KbDocVersion
	if up.DocID != 0 {
		if len(arc.Docs) != 1 {
			return fail("上传新版本时只能包含一个 md 文件")
		}
		var doc model.KbDocument
		if err := s.db.First(&doc, up.DocID).Error; err != nil {
			return fail("文档已被删除")
		}
		target = &doc
		if doc.ActiveVersion > 0 {
			var v model.KbDocVersion
			if err := s.db.Where("doc_id = ? AND version = ?", doc.ID, doc.ActiveVersion).First(&v).Error; err == nil {
				targetVersion = &v
			}
		}
	}
	aiCfg, err := s.aiConfig()
	if err != nil {
		return err
	}

	// 重新解析时先清掉上一次的草稿
	var old []model.KbDraftItem
	if err := s.db.Select("id", "body_key").Where("upload_id = ?", up.ID).Find(&old).Error; err != nil {
		return err
	}
	var items []model.KbDraftItem
	for _, docPath := range arc.Docs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := draftParser{s: s, ctx: ctx, kb: kb, up: up, arc: arc, docPath: docPath, vision: aiCfg.Vision,
			target: target, targetVersion: targetVersion}
		item := p.parse()
		item.Warnings = append(item.Warnings, arc.Warnings...)
		item.Images = p.links
		items = append(items, item)
	}
	markInternalDuplicates(items)
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if len(old) > 0 {
			ids := make([]uint, 0, len(old))
			for _, it := range old {
				ids = append(ids, it.ID)
			}
			if err := tx.Where("owner_type = ? AND owner_id IN ?", model.KbImageOwnerDraft, ids).Delete(&model.KbImageRef{}).Error; err != nil {
				return err
			}
			if err := tx.Where("upload_id = ?", up.ID).Delete(&model.KbDraftItem{}).Error; err != nil {
				return err
			}
		}
		for i := range items {
			if err := tx.Create(&items[i]).Error; err != nil {
				return err
			}
			refs := imageRefs(items[i].Images, model.KbImageOwnerDraft, items[i].ID)
			if len(refs) > 0 {
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&refs).Error; err != nil {
					return err
				}
			}
		}
		return tx.Model(&up).Updates(map[string]any{"status": model.KbUploadReady, "error": ""}).Error
	})
	if err != nil {
		return err
	}
	for _, it := range old {
		s.deleteBodyIfUnused(it.BodyKey)
	}
	return nil
}

func imageRefs(links []model.KbImageLink, ownerType string, ownerID uint) []model.KbImageRef {
	seen := map[uint]bool{}
	var refs []model.KbImageRef
	for _, l := range links {
		if l.ImageID != 0 && !seen[l.ImageID] {
			seen[l.ImageID] = true
			refs = append(refs, model.KbImageRef{ImageID: l.ImageID, OwnerType: ownerType, OwnerID: ownerID})
		}
	}
	return refs
}

// markInternalDuplicates 标记同一个 zip 内路径相同（不区分大小写）或内容相同的文件
func markInternalDuplicates(items []model.KbDraftItem) {
	keys := map[string]string{}
	hashes := map[string]string{}
	for i := range items {
		it := &items[i]
		if it.Status != model.KbDraftOK && it.Status != model.KbDraftInvalid {
			continue
		}
		if first, ok := keys[it.DocKey]; ok {
			it.Status, it.Message = model.KbDraftDuplicateName, "与压缩包内的 "+first+" 同名"
			continue
		}
		keys[it.DocKey] = it.Path
		if first, ok := hashes[it.ContentHash]; ok && it.ContentHash != "" {
			it.Status, it.Message = model.KbDraftDuplicateContent, "与压缩包内的 "+first+" 内容相同"
			continue
		}
		hashes[it.ContentHash] = it.Path
	}
}

// openUpload 读取上传的文件；单个 md 也包装成只有一个文件的 archive
func (s *Service) openUpload(up model.KbUpload) (*archive, error) {
	f, err := s.store.Open(up.StorageKey)
	if err != nil {
		return nil, errors.New("上传的文件已丢失，请重新上传")
	}
	defer f.Close()
	if strings.ToLower(path.Ext(up.FileName)) == ".zip" {
		st, err := f.Stat()
		if err != nil {
			return nil, err
		}
		return extractZip(f, st.Size(), s.cfg)
	}
	data, err := io.ReadAll(io.LimitReader(f, s.cfg.MaxMDBytes+1))
	if err != nil {
		return nil, err
	}
	return &archive{Docs: []string{up.FileName}, Files: map[string][]byte{up.FileName: data}}, nil
}

// draftParser 解析上传中的一个 md 文件
type draftParser struct {
	s             *Service
	ctx           context.Context
	kb            model.KbBase
	up            model.KbUpload
	arc           *archive
	docPath       string
	vision        model.AIModelConfig
	target        *model.KbDocument
	targetVersion *model.KbDocVersion

	links []model.KbImageLink
}

func (p *draftParser) parse() model.KbDraftItem {
	item := model.KbDraftItem{UploadID: p.up.ID, Path: p.docPath, DocKey: docKey(p.docPath), Status: model.KbDraftOK}
	if p.target != nil {
		item.DocKey = p.target.DocKey
	}
	data := p.arc.Files[p.docPath]
	item.Size = int64(len(data))
	text, err := normalizeText(data)
	if err != nil {
		item.Status, item.Message = model.KbDraftInvalid, err.Error()
		return item
	}
	raw, body, _ := splitFrontMatter(text)
	meta, warnings, err := parseFrontMatter(raw)
	item.Warnings = warnings
	if err != nil {
		item.Warnings = append(item.Warnings, err.Error()+"，已忽略 front matter")
		meta = model.KbMetadata{}
	}
	if strings.TrimSpace(body) == "" {
		item.Status, item.Message = model.KbDraftInvalid, "正文为空"
		return item
	}
	parsed := parseMarkdown(body)
	if p.targetVersion != nil {
		inheritMetadata(&meta, p.targetVersion.Metadata)
	}
	if meta.Title == "" {
		meta.Title = parsed.H1
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSuffix(path.Base(p.docPath), path.Ext(p.docPath))
	}
	item.MetaErrors = NormalizeMetadata(&meta)
	item.Metadata = meta

	images, imgWarnings := p.resolveImages(parsed, meta.Title)
	item.Warnings = append(item.Warnings, imgWarnings...)
	chunks := buildChunks(parsed, images, meta, item.Metadata.Title, p.up.Options)
	if len(chunks) == 0 {
		item.Status, item.Message = model.KbDraftInvalid, "没有可入库的内容"
		return item
	}
	item.Chunks = chunks
	item.ChunkCount = len(chunks)
	item.ContentHash = contentHash(body, images)
	item.MetaHash = metaHash(meta)
	key, err := p.s.store.Put("bodies", []byte(body), ".md")
	if err != nil {
		item.Status, item.Message = model.KbDraftFailed, "保存正文失败："+err.Error()
		return item
	}
	item.BodyKey = key
	p.s.classifyItem(&item, p.up)
	return item
}

// resolvedImage 为一处图片引用的解析结果，Image 为 nil 表示缺失或被过滤
type resolvedImage struct {
	Ref    imageRef
	Image  *model.KbImage
	Reason string
}

// resolveImages 读取、校验、去重并识别文档中的图片
func (p *draftParser) resolveImages(parsed parsedMarkdown, docTitle string) ([]resolvedImage, []string) {
	var warnings []string
	out := make([]resolvedImage, len(parsed.Images))
	refs := parsed.Images
	if len(refs) > p.s.cfg.MaxImagesPerDoc {
		warnings = append(warnings, fmt.Sprintf("图片超过%d张，之后的图片不做识别", p.s.cfg.MaxImagesPerDoc))
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	fetchSem := make(chan struct{}, 4)
	for i, ref := range refs {
		out[i].Ref = ref
		if i >= p.s.cfg.MaxImagesPerDoc {
			out[i].Reason = "超过单篇文档的图片数量上限"
			continue
		}
		wg.Add(1)
		go func(i int, ref imageRef) {
			defer wg.Done()
			fetchSem <- struct{}{}
			defer func() { <-fetchSem }()
			img, reason := p.loadImage(ref)
			mu.Lock()
			out[i].Image, out[i].Reason = img, reason
			mu.Unlock()
		}(i, ref)
	}
	wg.Wait()

	// 同一张图片只识别一次
	pending := map[uint]*model.KbImage{}
	contexts := map[uint]resolvedImage{}
	for _, r := range out {
		if r.Image != nil && needsDescribe(r.Image) {
			if _, ok := pending[r.Image.ID]; !ok {
				pending[r.Image.ID] = r.Image
				contexts[r.Image.ID] = r
			}
		}
	}
	canDescribe := p.kb.Settings.ImageEnabled && p.vision.Configured()
	for id, img := range pending {
		if !canDescribe {
			img.Status = model.KbImageSkipped
			if !p.kb.Settings.ImageEnabled {
				img.Error = skipDisabled
			} else {
				img.Error = skipNoVision
			}
			_ = p.s.db.Model(img).Updates(map[string]any{"status": img.Status, "error": img.Error}).Error
			continue
		}
		wg.Add(1)
		go func(img *model.KbImage, r resolvedImage) {
			defer wg.Done()
			p.s.describeImage(p.ctx, p.vision, img, docTitle, pathAtLine(parsed.Blocks, r.Ref.Line), r.Ref.Alt, textNearLine(parsed.Blocks, r.Ref.Line))
		}(img, contexts[id])
	}
	wg.Wait()

	failed := 0
	for i, r := range out {
		link := model.KbImageLink{Dest: truncate(r.Ref.Dest, 500), Alt: r.Ref.Alt, Line: r.Ref.Line, Reason: r.Reason}
		if r.Image != nil {
			link.ImageID = r.Image.ID
			if r.Image.Status == model.KbImageFailed {
				failed++
			}
		}
		if r.Reason != "" && r.Image == nil && r.Reason != errImageTooSmall.Error() {
			warnings = append(warnings, fmt.Sprintf("第%d行的图片 %s：%s", r.Ref.Line, truncate(r.Ref.Dest, 80), r.Reason))
		}
		out[i] = r
		p.links = append(p.links, link)
	}
	if failed > 0 {
		warnings = append(warnings, fmt.Sprintf("%d张图片识别失败，可在预览中重新识别或手动填写描述", failed))
	}
	return out, warnings
}

// needsDescribe 表示图片待识别；之前因未配置视觉模型或关闭识别而跳过的，条件满足后也会补识别
func needsDescribe(img *model.KbImage) bool {
	return img.Status == model.KbImagePending ||
		(img.Status == model.KbImageSkipped && (img.Error == skipNoVision || img.Error == skipDisabled))
}

const (
	skipNoVision = "未配置视觉模型"
	skipDisabled = "知识库关闭了图片识别"
	skipDecor    = "模型判断为装饰性图片"
)

// loadImage 按来源读取图片并登记到知识库；返回 nil 时 reason 为原因
func (p *draftParser) loadImage(ref imageRef) (*model.KbImage, string) {
	dest := ref.Dest
	if dest == "" {
		return nil, "图片地址为空"
	}
	var data []byte
	var err error
	switch classifyImage(dest) {
	case sourceDataURI:
		data, err = decodeDataURI(dest, p.s.cfg.MaxImageBytes)
	case sourceRemote:
		ctx, cancel := context.WithTimeout(p.ctx, remoteTimeout)
		data, err = fetchRemoteImage(ctx, dest, p.s.cfg.MaxImageBytes)
		cancel()
	case sourceLocalAbs:
		return nil, "本地绝对路径的图片无法读取，请改用相对路径并与 md 一起打包为 zip 上传"
	default:
		if len(p.arc.Files) <= 1 {
			return nil, "相对路径的图片需与 md 一起打包为 zip 上传"
		}
		data, _, err = resolveZipImage(p.arc.Files, p.docPath, dest)
	}
	if err != nil {
		return nil, err.Error()
	}
	img, err := checkImage(data)
	if errors.Is(err, errImageTooSmall) {
		return nil, err.Error()
	}
	if err != nil {
		return nil, err.Error()
	}
	rec, err := p.s.saveImage(p.kb.ID, img)
	if err != nil {
		return nil, "保存图片失败：" + err.Error()
	}
	return rec, ""
}

// saveImage 同一知识库内按哈希去重；其他知识库已识别过同一张图片时直接复用描述
func (s *Service) saveImage(kbID uint, img imageData) (*model.KbImage, error) {
	var rec model.KbImage
	err := s.db.Where("kb_id = ? AND content_hash = ?", kbID, img.Hash).First(&rec).Error
	if err == nil {
		return &rec, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	key, err := s.store.Put("images", img.Data, imageMimeExt[img.Mime])
	if err != nil {
		return nil, err
	}
	rec = model.KbImage{KbID: kbID, ContentHash: img.Hash, StorageKey: key, Mime: img.Mime, Width: img.Width,
		Height: img.Height, Size: int64(len(img.Data)), Status: model.KbImagePending}
	var cached model.KbImage
	if s.db.Where("content_hash = ? AND status = ?", img.Hash, model.KbImageOK).Order("manual DESC, id").First(&cached).Error == nil {
		rec.Status, rec.Summary, rec.Description = model.KbImageOK, cached.Summary, cached.Description
	}
	if err := s.db.Create(&rec).Error; err != nil {
		_ = s.store.Delete(key)
		// 并发解析同一张图片时，另一方已先写入
		if s.db.Where("kb_id = ? AND content_hash = ?", kbID, img.Hash).First(&rec).Error == nil {
			return &rec, nil
		}
		return nil, err
	}
	return &rec, nil
}

// describeImage 调用视觉模型识别图片并保存结果，失败时记录原因，不影响文档入库
func (s *Service) describeImage(ctx context.Context, cfg model.AIModelConfig, img *model.KbImage, docTitle, titlePath, alt, near string) {
	select {
	case s.visionSem <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-s.visionSem }()
	data, err := s.store.Get(img.StorageKey)
	if err != nil {
		img.Status, img.Error = model.KbImageFailed, "读取图片失败"
	} else {
		dataURL := "data:" + img.Mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		var reply string
		reply, err = llm.Describe(ctx, cfg, visionPrompt(docTitle, titlePath, alt, near), dataURL)
		switch {
		case err != nil:
			img.Status, img.Error = model.KbImageFailed, truncate(err.Error(), 480)
		default:
			summary, desc, decorative := parseVisionReply(reply)
			if decorative {
				img.Status, img.Error, img.Summary, img.Description = model.KbImageSkipped, skipDecor, "", ""
			} else {
				img.Status, img.Error, img.Summary, img.Description = model.KbImageOK, "", summary, truncate(desc, 4000)
			}
		}
	}
	if err := s.db.Model(img).Updates(map[string]any{"status": img.Status, "error": img.Error,
		"summary": img.Summary, "description": img.Description}).Error; err != nil {
		s.log.Warn("保存图片识别结果失败", zap.Uint("image", img.ID), zap.Error(err))
	}
}

// pathAtLine 返回某行所在的完整标题路径
func pathAtLine(blocks []mdBlock, line int) string {
	var stack []string
	for _, b := range blocks {
		if b.LineStart > line {
			break
		}
		if b.Kind == blockHeading {
			for len(stack) >= b.Level {
				stack = stack[:len(stack)-1]
			}
			for len(stack) < b.Level-1 {
				stack = append(stack, "")
			}
			stack = append(stack, b.Title)
		}
	}
	return strings.Join(compactPath(stack), " > ")
}

// textNearLine 返回图片所在块及前一个块的文字，作为识别图片时的上下文
func textNearLine(blocks []mdBlock, line int) string {
	for i, b := range blocks {
		if line >= b.LineStart && line <= b.LineEnd {
			text := b.Text
			if i > 0 && blocks[i-1].Kind != blockHeading {
				text = blocks[i-1].Text + "\n" + text
			}
			return stripTokens(text)
		}
	}
	return ""
}

func stripTokens(s string) string {
	return replaceImageTokens(s, nil)
}

// buildChunks 生成正文切片、图片切片和摘要切片
func buildChunks(parsed parsedMarkdown, images []resolvedImage, meta model.KbMetadata, title string, opts model.KbChunkOptions) []model.KbDraftChunk {
	labels := make([]string, len(images))
	for i, r := range images {
		switch {
		case r.Image == nil:
			labels[i] = imageLabel(r.Ref.Alt, "", r.Reason != errImageTooSmall.Error())
			if r.Reason == errImageTooSmall.Error() {
				labels[i] = ""
			}
		case r.Image.Status == model.KbImageOK:
			labels[i] = imageLabel(r.Ref.Alt, r.Image.Summary, false)
		case r.Image.Status == model.KbImageSkipped && r.Image.Error == skipDecor:
			labels[i] = ""
		default:
			labels[i] = imageLabel(r.Ref.Alt, "", false)
		}
	}
	blocks := make([]mdBlock, 0, len(parsed.Blocks))
	for _, b := range parsed.Blocks {
		b.Text = strings.TrimSpace(replaceImageTokens(b.Text, labels))
		if b.Text != "" {
			blocks = append(blocks, b)
		}
	}
	chunks := chunkBlocks(blocks, opts)

	seen := map[uint]bool{}
	for _, r := range images {
		if r.Image == nil || r.Image.Status != model.KbImageOK || seen[r.Image.ID] || strings.TrimSpace(r.Image.Description) == "" {
			continue
		}
		seen[r.Image.ID] = true
		var b strings.Builder
		b.WriteString("[图片]")
		if r.Ref.Alt != "" {
			b.WriteString(" " + oneLine(r.Ref.Alt))
		}
		if r.Image.Summary != "" {
			b.WriteString("\n" + r.Image.Summary)
		}
		b.WriteString("\n" + r.Image.Description)
		content := b.String()
		chunks = append(chunks, model.KbDraftChunk{ChunkType: model.KbChunkImage, TitlePath: pathAtLine(parsed.Blocks, r.Ref.Line),
			Content: content, ImageID: r.Image.ID, LineStart: r.Ref.Line, LineEnd: r.Ref.Line, CharCount: runeLen(content)})
	}
	chunks = withSummaryChunk(chunks, meta)
	for i := range chunks {
		chunks[i].Seq = i
		chunks[i].ContentHash = chunkHash(chunks[i])
	}
	return chunks
}

// withSummaryChunk 按元数据重新生成摘要切片（没有摘要时去掉）
func withSummaryChunk(chunks []model.KbDraftChunk, meta model.KbMetadata) []model.KbDraftChunk {
	out := slices.DeleteFunc(slices.Clone(chunks), func(c model.KbDraftChunk) bool { return c.ChunkType == model.KbChunkSummary })
	if meta.Summary == "" {
		return out
	}
	content := "文档摘要：" + meta.Summary
	if len(meta.Tags) > 0 {
		content += "\n标签：" + strings.Join(meta.Tags, "、")
	}
	summary := model.KbDraftChunk{ChunkType: model.KbChunkSummary, Content: content, CharCount: runeLen(content)}
	summary.ContentHash = chunkHash(summary)
	return append([]model.KbDraftChunk{summary}, out...)
}

func chunkHash(c model.KbDraftChunk) string {
	return sha256Hex([]byte(c.ChunkType + "\n" + c.TitlePath + "\n" + c.Content))
}

// contentHash 由规范化后的正文和图片内容决定，与文件名和元数据无关
func contentHash(body string, images []resolvedImage) string {
	var hashes []string
	for _, r := range images {
		if r.Image != nil {
			hashes = append(hashes, r.Image.ContentHash)
		}
	}
	sort.Strings(hashes)
	hashes = slices.Compact(hashes)
	return sha256Hex([]byte(body + "\n" + strings.Join(hashes, ",")))
}

// classifyItem 检查同名、内容重复和新版本是否有变化，更新草稿状态
func (s *Service) classifyItem(item *model.KbDraftItem, up model.KbUpload) {
	if item.Status == model.KbDraftFailed || item.BodyKey == "" {
		return
	}
	item.Status, item.Message, item.ExistingDoc = model.KbDraftOK, "", 0
	if up.DocID == 0 {
		var doc model.KbDocument
		if s.db.Select("id", "name").Where("kb_id = ? AND doc_key = ?", up.KbID, item.DocKey).First(&doc).Error == nil {
			item.Status, item.ExistingDoc = model.KbDraftDuplicateName, doc.ID
			item.Message = "知识库中已有同名文档「" + doc.Name + "」，如需更新请在该文档上使用「上传新版本」"
			return
		}
	} else {
		var v model.KbDocVersion
		err := s.db.Joins("JOIN kb_documents d ON d.id = kb_doc_versions.doc_id AND d.active_version = kb_doc_versions.version").
			Where("kb_doc_versions.doc_id = ?", up.DocID).First(&v).Error
		if err == nil && v.ContentHash == item.ContentHash && v.MetaHash == item.MetaHash {
			item.Status, item.ExistingDoc, item.Message = model.KbDraftUnchanged, up.DocID, "与当前版本的内容和元数据完全相同，无需更新"
			return
		}
	}
	var dup model.KbDocument
	err := s.db.Model(&model.KbDocument{}).Select("kb_documents.id", "kb_documents.name").
		Joins("JOIN kb_doc_versions v ON v.doc_id = kb_documents.id AND v.version = kb_documents.active_version").
		Where("kb_documents.kb_id = ? AND v.content_hash = ? AND kb_documents.id <> ?", up.KbID, item.ContentHash, up.DocID).
		First(&dup).Error
	if err == nil {
		item.Status, item.ExistingDoc = model.KbDraftDuplicateContent, dup.ID
		item.Message = "与知识库中的「" + dup.Name + "」内容相同"
		return
	}
	if len(item.MetaErrors) > 0 {
		item.Status, item.Message = model.KbDraftInvalid, "元数据不合法，请修改后再入库"
	}
}

// UpdateDraftMetadata 修改草稿的元数据，重新生成摘要切片并重新检查
func (s *Service) UpdateDraftMetadata(a Actor, uploadID, itemID uint, meta model.KbMetadata) (model.KbDraftItem, error) {
	up, item, err := s.DraftItem(a, uploadID, itemID)
	if err != nil {
		return item, err
	}
	if up.Status != model.KbUploadReady || item.Confirmed {
		return item, errors.New("该文件已入库或正在解析，不能修改")
	}
	if item.BodyKey == "" {
		return item, errors.New("该文件解析失败，不能修改元数据")
	}
	errs := NormalizeMetadata(&meta)
	if meta.Title == "" {
		errs["title"] = "请填写标题"
	}
	item.Metadata, item.MetaErrors = meta, errs
	item.MetaHash = metaHash(meta)
	item.Chunks = withSummaryChunk(item.Chunks, meta)
	for i := range item.Chunks {
		item.Chunks[i].Seq = i
	}
	item.ChunkCount = len(item.Chunks)
	s.classifyItem(&item, up)
	err = s.db.Model(&item).Select("metadata", "meta_errors", "meta_hash", "chunks", "chunk_count", "status", "message", "existing_doc").
		Updates(&item).Error
	return item, err
}

// ConfirmResult 为确认入库时每个文件的结果
type ConfirmResult struct {
	ItemID uint   `json:"itemId"`
	Path   string `json:"path"`
	DocID  uint   `json:"docId"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

// Confirm 把选中的草稿写入文档和新版本并登记建索引任务；未选中的草稿随上传一起清理
func (s *Service) Confirm(a Actor, uploadID uint, itemIDs []uint) ([]ConfirmResult, error) {
	up, items, err := s.Upload(a, uploadID)
	if err != nil {
		return nil, err
	}
	if up.Status != model.KbUploadReady {
		return nil, errors.New("该上传未解析完成或已入库")
	}
	kb, err := s.ManagedBase(a, up.KbID)
	if err != nil {
		return nil, err
	}
	selected := map[uint]bool{}
	for _, id := range itemIDs {
		selected[id] = true
	}
	var results []ConfirmResult
	for _, it := range items {
		if !selected[it.ID] {
			continue
		}
		res := ConfirmResult{ItemID: it.ID, Path: it.Path}
		if it.Status != model.KbDraftOK {
			res.Error = it.Message
			if res.Error == "" {
				res.Error = "该文件不能入库"
			}
			results = append(results, res)
			continue
		}
		var full model.KbDraftItem
		if err := s.db.First(&full, it.ID).Error; err != nil {
			return results, err
		}
		docID, err := s.commitItem(a, kb, up, full)
		if err != nil {
			res.Error = err.Error()
		} else {
			res.OK, res.DocID = true, docID
		}
		results = append(results, res)
	}
	if len(results) == 0 {
		return nil, errors.New("请选择要入库的文件")
	}
	anyOK := slices.ContainsFunc(results, func(r ConfirmResult) bool { return r.OK })
	if anyOK {
		if err := s.db.Model(&up).Update("status", model.KbUploadConfirmed).Error; err != nil {
			return results, err
		}
		s.notify()
	}
	return results, nil
}

// commitItem 在一个事务中创建（或锁定）文档、写入新版本和切片、登记建索引任务
func (s *Service) commitItem(a Actor, kb model.KbBase, up model.KbUpload, item model.KbDraftItem) (uint, error) {
	var docID uint
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var doc model.KbDocument
		if up.DocID == 0 {
			doc = model.KbDocument{KbID: kb.ID, DocKey: item.DocKey, Name: item.Path, Status: model.KbDocBuilding,
				Enabled: true, CreatedBy: a.UserID, UpdatedBy: a.UserID}
			applyMetadata(&doc, item.Metadata)
			if err := tx.Create(&doc).Error; err != nil {
				if isDuplicateKey(err) {
					return errors.New("知识库中已有同名文档，请在该文档上使用「上传新版本」")
				}
				return err
			}
		} else {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&doc, up.DocID).Error; err != nil {
				return errors.New("文档已被删除")
			}
			if doc.BuildingVersion != 0 {
				return errors.New("该文档有版本正在建索引，请稍后再试")
			}
		}
		v, err := s.nextVersion(tx, doc.ID)
		if err != nil {
			return err
		}
		version := model.KbDocVersion{KbID: kb.ID, DocID: doc.ID, Version: v, Status: model.KbVersionBuilding, Source: "upload",
			FileName: item.Path, ContentHash: item.ContentHash, MetaHash: item.MetaHash, Metadata: item.Metadata,
			BodyKey: item.BodyKey, Images: item.Images, Size: item.Size, ChunkCount: len(item.Chunks), CreatedBy: a.UserID}
		if err := s.createVersion(tx, &version, item.Chunks); err != nil {
			return err
		}
		if err := tx.Model(&model.KbDocument{}).Where("id = ?", doc.ID).
			Updates(map[string]any{"building_version": v, "updated_by": a.UserID}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.KbDraftItem{}).Where("id = ?", item.ID).
			Updates(map[string]any{"confirmed": true, "doc_id": doc.ID}).Error; err != nil {
			return err
		}
		docID = doc.ID
		return nil
	})
	return docID, err
}

func (s *Service) nextVersion(tx *gorm.DB, docID uint) (int, error) {
	var maxVersion int
	err := tx.Model(&model.KbDocVersion{}).Where("doc_id = ?", docID).Select("COALESCE(MAX(version), 0)").Scan(&maxVersion).Error
	return maxVersion + 1, err
}

// createVersion 写入版本、切片、图片引用和建索引任务
func (s *Service) createVersion(tx *gorm.DB, version *model.KbDocVersion, chunks []model.KbDraftChunk) error {
	if err := tx.Create(version).Error; err != nil {
		return err
	}
	rows := make([]model.KbChunk, 0, len(chunks))
	for i, c := range chunks {
		rows = append(rows, model.KbChunk{KbID: version.KbID, DocID: version.DocID, Version: version.Version, Seq: i,
			ChunkType: c.ChunkType, TitlePath: truncate(c.TitlePath, 490), Content: c.Content, ContentHash: c.ContentHash,
			ImageID: c.ImageID, LineStart: c.LineStart, LineEnd: c.LineEnd, CharCount: c.CharCount, Enabled: true})
	}
	if len(rows) > 0 {
		if err := tx.CreateInBatches(rows, 200).Error; err != nil {
			return err
		}
	}
	if refs := imageRefs(version.Images, model.KbImageOwnerVersion, version.ID); len(refs) > 0 {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&refs).Error; err != nil {
			return err
		}
	}
	return s.enqueue(tx, model.KbTaskBuildVersion, version.KbID, version.ID, "")
}

func applyMetadata(doc *model.KbDocument, meta model.KbMetadata) {
	doc.Title, doc.Author, doc.Tags, doc.Category = meta.Title, meta.Author, meta.Tags, meta.Category
	doc.AppliesTo, doc.EffectiveDate = meta.AppliesTo, meta.EffectiveDate
	if doc.Tags == nil {
		doc.Tags = []string{}
	}
}

func isDuplicateKey(err error) bool {
	msg := err.Error()
	return errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(msg, "Duplicate entry") || strings.Contains(msg, "UNIQUE constraint failed")
}

// UpdateImage 人工修改图片描述；uploadID 不为 0 时重新解析该上传以更新预览
func (s *Service) UpdateImage(a Actor, imageID uint, summary, description string, uploadID uint) error {
	img, err := s.managedImage(a, imageID)
	if err != nil {
		return err
	}
	summary, description = truncate(oneLine(summary), 60), strings.TrimSpace(description)
	if description == "" {
		return errors.New("请填写图片描述")
	}
	if runeLen(description) > 4000 {
		return errors.New("图片描述不能超过4000个字符")
	}
	if summary == "" {
		summary = truncate(oneLine(description), 30)
	}
	err = s.db.Model(&img).Updates(map[string]any{"summary": summary, "description": description,
		"status": model.KbImageOK, "error": "", "manual": true}).Error
	if err != nil || uploadID == 0 {
		return err
	}
	return s.Rechunk(a, uploadID, model.KbChunkOptions{})
}

// RedescribeImage 重新识别图片；uploadID 不为 0 时重新解析该上传，识别在解析任务中进行
func (s *Service) RedescribeImage(a Actor, imageID, uploadID uint) error {
	img, err := s.managedImage(a, imageID)
	if err != nil {
		return err
	}
	err = s.db.Model(&img).Updates(map[string]any{"status": model.KbImagePending, "error": "", "manual": false}).Error
	if err != nil || uploadID == 0 {
		return err
	}
	return s.Rechunk(a, uploadID, model.KbChunkOptions{})
}

func (s *Service) managedImage(a Actor, id uint) (model.KbImage, error) {
	var img model.KbImage
	if err := s.db.First(&img, id).Error; err != nil {
		return img, notFound(err)
	}
	_, err := s.ManagedBase(a, img.KbID)
	return img, err
}

// Image 返回用户可查看的图片文件
func (s *Service) Image(a Actor, id uint) (model.KbImage, *os.File, error) {
	var img model.KbImage
	if err := s.db.First(&img, id).Error; err != nil {
		return img, nil, notFound(err)
	}
	if _, err := s.Base(a, img.KbID); err != nil {
		return img, nil, err
	}
	f, err := s.store.Open(img.StorageKey)
	if err != nil {
		return img, nil, ErrNotFound
	}
	return img, f, nil
}
