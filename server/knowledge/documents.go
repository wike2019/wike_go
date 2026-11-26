package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/wike2019/server/model"
)

// BaseInput 为新建或修改知识库的参数
type BaseInput struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Visibility  string            `json:"visibility"`
	Settings    *model.KbSettings `json:"settings"`
}

func (in *BaseInput) normalize() error {
	in.Name = oneLine(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	switch {
	case in.Name == "":
		return errors.New("请输入知识库名称")
	case runeLen(in.Name) > 64:
		return errors.New("知识库名称不能超过64个字符")
	case runeLen(in.Description) > 500:
		return errors.New("描述不能超过500个字符")
	}
	if in.Visibility == "" {
		in.Visibility = model.KbVisibilityPrivate
	}
	if in.Visibility != model.KbVisibilityPrivate && in.Visibility != model.KbVisibilityPublic {
		return errors.New("可见范围无效")
	}
	if in.Settings != nil {
		return validateSettings(in.Settings)
	}
	return nil
}

func validateSettings(s *model.KbSettings) error {
	check := func(ok bool, msg string) error {
		if !ok {
			return errors.New(msg)
		}
		return nil
	}
	score := func(v float64) bool { return v >= 0 && v <= 1 }
	for _, err := range []error{
		check(s.ChunkMaxChars >= 200 && s.ChunkMaxChars <= 4000, "切片长度需为200-4000个字符"),
		check(s.ChunkOverlap >= 0 && s.ChunkOverlap < s.ChunkMaxChars/2, "重叠长度需小于切片长度的一半"),
		check(s.SplitLevel >= 1 && s.SplitLevel <= 6, "切分标题级别需为1-6"),
		check(s.VectorTopK >= 1 && s.VectorTopK <= 200, "向量召回数量需为1-200"),
		check(s.TextTopK >= 0 && s.TextTopK <= 200, "全文召回数量需为0-200"),
		check(s.VectorWeight >= 0 && s.VectorWeight <= 10 && s.TextWeight >= 0 && s.TextWeight <= 10, "融合权重需为0-10"),
		check(score(s.VectorMinScore) && score(s.RerankMinScore) && score(s.RelativeRatio) && score(s.FallbackMinScore), "分数阈值需为0-1"),
		check(s.TextMinMatch >= 0 && s.TextMinMatch <= 100, "全文最少命中比例需为0-100"),
		check(s.TopN >= 1 && s.TopN <= 20, "交给模型的切片数需为1-20"),
		check(s.MaxContextChars >= 500 && s.MaxContextChars <= 50000, "资料总长度需为500-50000个字符"),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// BaseView 为列表中的知识库，附带文档数和当前用户能否管理
type BaseView struct {
	model.KbBase
	DocCount  int64 `json:"docCount"`
	CanManage bool  `json:"canManage"`
}

func (s *Service) ListBases(a Actor) ([]BaseView, error) {
	q := s.db.Order("id DESC")
	if !a.Admin {
		q = q.Where("created_by = ? OR visibility = ?", a.UserID, model.KbVisibilityPublic)
	}
	var bases []model.KbBase
	if err := q.Find(&bases).Error; err != nil {
		return nil, err
	}
	counts := map[uint]int64{}
	if len(bases) > 0 {
		ids := make([]uint, len(bases))
		for i, b := range bases {
			ids[i] = b.ID
		}
		var rows []struct {
			KbID  uint
			Count int64
		}
		if err := s.db.Model(&model.KbDocument{}).Select("kb_id, COUNT(*) AS count").Where("kb_id IN ?", ids).
			Group("kb_id").Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			counts[r.KbID] = r.Count
		}
	}
	out := make([]BaseView, len(bases))
	for i, b := range bases {
		out[i] = BaseView{KbBase: b, DocCount: counts[b.ID], CanManage: a.canManage(b)}
	}
	return out, nil
}

func (s *Service) CreateBase(a Actor, in BaseInput) (model.KbBase, error) {
	if err := in.normalize(); err != nil {
		return model.KbBase{}, err
	}
	settings := model.DefaultKbSettings()
	if in.Settings != nil {
		settings = *in.Settings
	}
	kb := model.KbBase{Name: in.Name, Description: in.Description, Visibility: in.Visibility, CreatedBy: a.UserID, Settings: settings}
	return kb, s.db.Create(&kb).Error
}

func (s *Service) UpdateBase(a Actor, id uint, in BaseInput) (model.KbBase, error) {
	kb, err := s.ManagedBase(a, id)
	if err != nil {
		return kb, err
	}
	if err := in.normalize(); err != nil {
		return kb, err
	}
	kb.Name, kb.Description, kb.Visibility = in.Name, in.Description, in.Visibility
	if in.Settings != nil {
		kb.Settings = *in.Settings
	}
	return kb, s.db.Model(&kb).Select("name", "description", "visibility", "settings").Updates(&kb).Error
}

// DeleteBase 立即删除知识库记录（检索随即不可用），索引和文件由后台任务清理
func (s *Service) DeleteBase(a Actor, id uint) error {
	kb, err := s.ManagedBase(a, id)
	if err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.KbBase{}, kb.ID).Error; err != nil {
			return err
		}
		return s.enqueue(tx, model.KbTaskDeleteKb, kb.ID, kb.ID, fmt.Sprint(kb.Dimension))
	})
	if err == nil {
		s.notify()
	}
	return err
}

// DocQuery 为文档列表的筛选条件
type DocQuery struct {
	Keyword  string
	Tag      string
	Category string
	Status   string
	Offset   int
	Limit    int
}

func (s *Service) ListDocs(a Actor, kbID uint, q DocQuery) ([]model.KbDocument, int64, error) {
	if _, err := s.Base(a, kbID); err != nil {
		return nil, 0, err
	}
	db := s.db.Model(&model.KbDocument{}).Where("kb_id = ?", kbID)
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + escapeLike(kw) + "%"
		db = db.Where("name LIKE ? OR title LIKE ?", like, like)
	}
	if q.Tag != "" {
		db = db.Where("tags LIKE ?", "%"+escapeLike(jsonString(q.Tag))+"%")
	}
	if q.Category != "" {
		db = db.Where("category = ?", q.Category)
	}
	switch q.Status {
	case "":
	case "disabled":
		db = db.Where("enabled = ?", false)
	case "updating":
		db = db.Where("building_version <> 0")
	default:
		db = db.Where("status = ?", q.Status)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	docs := []model.KbDocument{}
	err := db.Order("updated_at DESC, id DESC").Offset(q.Offset).Limit(q.Limit).Find(&docs).Error
	return docs, total, err
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (s *Service) doc(a Actor, id uint) (model.KbDocument, model.KbBase, error) {
	var doc model.KbDocument
	if err := s.db.First(&doc, id).Error; err != nil {
		return doc, model.KbBase{}, notFound(err)
	}
	kb, err := s.Base(a, doc.KbID)
	return doc, kb, err
}

func (s *Service) managedDoc(a Actor, id uint) (model.KbDocument, error) {
	doc, kb, err := s.doc(a, id)
	if err != nil {
		return doc, err
	}
	if !a.canManage(kb) {
		return doc, errors.New("只有知识库的创建人和超级管理员可以修改")
	}
	return doc, nil
}

// DocDetail 为文档详情：文档、全部版本和生效版本的元数据
type DocDetail struct {
	Document model.KbDocument     `json:"document"`
	Metadata model.KbMetadata     `json:"metadata"`
	Versions []model.KbDocVersion `json:"versions"`
}

func (s *Service) Doc(a Actor, id uint) (DocDetail, error) {
	doc, _, err := s.doc(a, id)
	if err != nil {
		return DocDetail{}, err
	}
	d := DocDetail{Document: doc, Versions: []model.KbDocVersion{}}
	if err := s.db.Omit("images").Where("doc_id = ?", id).Order("version DESC").Find(&d.Versions).Error; err != nil {
		return d, err
	}
	for _, v := range d.Versions {
		if v.Version == doc.ActiveVersion || (doc.ActiveVersion == 0 && v.Version == doc.BuildingVersion) {
			d.Metadata = v.Metadata
		}
	}
	return d, nil
}

// DeleteDoc 立即删除文档记录（检索随即不再返回），索引和文件由后台任务清理
func (s *Service) DeleteDoc(a Actor, id uint) error {
	doc, err := s.managedDoc(a, id)
	if err != nil {
		return err
	}
	var kb model.KbBase
	if err := s.db.First(&kb, doc.KbID).Error; err != nil {
		return notFound(err)
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.KbDocument{}, doc.ID).Error; err != nil {
			return err
		}
		return s.enqueue(tx, model.KbTaskDeleteDoc, doc.KbID, doc.ID, fmt.Sprint(kb.Dimension))
	})
	if err == nil {
		s.notify()
	}
	return err
}

// SetDocEnabled 停用的文档不参与检索
func (s *Service) SetDocEnabled(a Actor, id uint, enabled bool) error {
	doc, err := s.managedDoc(a, id)
	if err != nil {
		return err
	}
	return s.db.Model(&doc).Update("enabled", enabled).Error
}

// UpdateDocMetadata 只改元数据也生成新版本：正文和图片沿用当前版本，内容不变的切片复用向量（标题改变时需重新生成）
func (s *Service) UpdateDocMetadata(a Actor, id uint, meta model.KbMetadata) (map[string]string, error) {
	doc, err := s.managedDoc(a, id)
	if err != nil {
		return nil, err
	}
	errs := NormalizeMetadata(&meta)
	if meta.Title == "" {
		errs["title"] = "请填写标题"
	}
	if len(errs) > 0 {
		return errs, errors.New("元数据不合法")
	}
	if doc.ActiveVersion == 0 {
		return nil, errors.New("文档还没有生效的版本，请等待建索引完成")
	}
	if doc.BuildingVersion != 0 {
		return nil, errors.New("该文档有版本正在建索引，请稍后再试")
	}
	var cur model.KbDocVersion
	if err := s.db.Where("doc_id = ? AND version = ?", doc.ID, doc.ActiveVersion).First(&cur).Error; err != nil {
		return nil, err
	}
	hash := metaHash(meta)
	if hash == cur.MetaHash {
		return nil, errors.New("元数据没有变化")
	}
	var chunks []model.KbChunk
	if err := s.db.Where("doc_id = ? AND version = ?", doc.ID, cur.Version).Order("seq").Find(&chunks).Error; err != nil {
		return nil, err
	}
	drafts := make([]model.KbDraftChunk, 0, len(chunks))
	for _, c := range chunks {
		drafts = append(drafts, model.KbDraftChunk{ChunkType: c.ChunkType, TitlePath: c.TitlePath, Content: c.Content,
			ContentHash: c.ContentHash, ImageID: c.ImageID, LineStart: c.LineStart, LineEnd: c.LineEnd, CharCount: c.CharCount})
	}
	drafts = withSummaryChunk(drafts, meta)
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var locked model.KbDocument
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, doc.ID).Error; err != nil {
			return err
		}
		if locked.BuildingVersion != 0 || locked.ActiveVersion != cur.Version {
			return errors.New("该文档已被其他人更新，请刷新后再试")
		}
		v, err := s.nextVersion(tx, doc.ID)
		if err != nil {
			return err
		}
		version := model.KbDocVersion{KbID: doc.KbID, DocID: doc.ID, Version: v, Status: model.KbVersionBuilding, Source: "metadata",
			FileName: cur.FileName, ContentHash: cur.ContentHash, MetaHash: hash, Metadata: meta, BodyKey: cur.BodyKey,
			Images: cur.Images, Size: cur.Size, ChunkCount: len(drafts), CreatedBy: a.UserID}
		if err := s.createVersion(tx, &version, drafts); err != nil {
			return err
		}
		return tx.Model(&locked).Updates(map[string]any{"building_version": v, "updated_by": a.UserID}).Error
	})
	if err == nil {
		s.notify()
	}
	return nil, err
}

// RetryDoc 重新为最近一次失败的版本建索引
func (s *Service) RetryDoc(a Actor, id uint) error {
	doc, err := s.managedDoc(a, id)
	if err != nil {
		return err
	}
	if doc.BuildingVersion != 0 {
		return errors.New("该文档正在建索引")
	}
	var v model.KbDocVersion
	err = s.db.Where("doc_id = ? AND status = ? AND version > ?", doc.ID, model.KbVersionFailed, doc.ActiveVersion).
		Order("version DESC").First(&v).Error
	if err != nil {
		return errors.New("没有需要重试的版本")
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.KbDocument{}).Where("id = ? AND building_version = 0", doc.ID).
			Updates(map[string]any{"building_version": v.Version, "error": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("该文档正在建索引")
		}
		if doc.ActiveVersion == 0 {
			if err := tx.Model(&model.KbDocument{}).Where("id = ?", doc.ID).Update("status", model.KbDocBuilding).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&v).Updates(map[string]any{"status": model.KbVersionBuilding, "error": ""}).Error; err != nil {
			return err
		}
		return s.enqueue(tx, model.KbTaskBuildVersion, doc.KbID, v.ID, "")
	})
	if err == nil {
		s.notify()
	}
	return err
}

// VersionChunks 返回某个版本的切片；旧版本的切片在切换后会被清理
func (s *Service) VersionChunks(a Actor, docID uint, version int) ([]model.KbChunk, error) {
	if _, _, err := s.doc(a, docID); err != nil {
		return nil, err
	}
	chunks := []model.KbChunk{}
	err := s.db.Where("doc_id = ? AND version = ?", docID, version).Order("seq").Find(&chunks).Error
	return chunks, err
}

// ImageView 为预览中的一张图片，URL 已签名
type ImageView struct {
	model.KbImageLink
	URL         string `json:"url,omitempty"`
	Status      string `json:"status,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Description string `json:"description,omitempty"`
	Error       string `json:"error,omitempty"`
	Manual      bool   `json:"manual,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// FileView 为原文预览：规范化后的正文和其中的图片
type FileView struct {
	Name     string           `json:"name"`
	Body     string           `json:"body"`
	Metadata model.KbMetadata `json:"metadata"`
	Images   []ImageView      `json:"images"`
}

func (s *Service) VersionFile(a Actor, docID uint, version int) (FileView, error) {
	if _, _, err := s.doc(a, docID); err != nil {
		return FileView{}, err
	}
	var v model.KbDocVersion
	if err := s.db.Where("doc_id = ? AND version = ?", docID, version).First(&v).Error; err != nil {
		return FileView{}, notFound(err)
	}
	body, err := s.store.Get(v.BodyKey)
	if err != nil {
		return FileView{}, errors.New("该版本的原文已被清理")
	}
	return FileView{Name: v.FileName, Body: string(body), Metadata: v.Metadata, Images: s.ImageViews(a, v.Images)}, nil
}

// DraftFile 返回草稿的原文预览
func (s *Service) DraftFile(a Actor, uploadID, itemID uint) (FileView, model.KbDraftItem, error) {
	_, item, err := s.DraftItem(a, uploadID, itemID)
	if err != nil {
		return FileView{}, item, err
	}
	view := FileView{Name: item.Path, Metadata: item.Metadata, Images: s.ImageViews(a, item.Images)}
	if item.BodyKey != "" {
		body, err := s.store.Get(item.BodyKey)
		if err != nil {
			return view, item, errors.New("草稿的正文已被清理")
		}
		view.Body = string(body)
	}
	return view, item, nil
}

// ImageViews 为图片引用附上签名地址和识别结果
func (s *Service) ImageViews(a Actor, links []model.KbImageLink) []ImageView {
	ids := make([]uint, 0, len(links))
	for _, l := range links {
		if l.ImageID != 0 {
			ids = append(ids, l.ImageID)
		}
	}
	images := map[uint]model.KbImage{}
	if len(ids) > 0 {
		var rows []model.KbImage
		s.db.Where("id IN ?", ids).Find(&rows)
		for _, img := range rows {
			images[img.ID] = img
		}
	}
	out := make([]ImageView, 0, len(links))
	for _, l := range links {
		v := ImageView{KbImageLink: l}
		if img, ok := images[l.ImageID]; ok {
			v.URL = s.signer.SignURL(img.ID, a.UserID)
			v.Status, v.Summary, v.Description, v.Error, v.Manual = img.Status, img.Summary, img.Description, img.Error, img.Manual
			v.Width, v.Height = img.Width, img.Height
		}
		out = append(out, v)
	}
	return out
}

// MetadataOptions 为筛选下拉框提供知识库中已有的分类、标签、适用版本和自定义字段名
type MetadataOptions struct {
	Categories []string `json:"categories"`
	Tags       []string `json:"tags"`
	AppliesTo  []string `json:"appliesTo"`
	CustomKeys []string `json:"customKeys"`
}

func (s *Service) MetadataOptions(a Actor, kbID uint) (MetadataOptions, error) {
	out := MetadataOptions{Categories: []string{}, Tags: []string{}, AppliesTo: []string{}, CustomKeys: []string{}}
	if _, err := s.Base(a, kbID); err != nil {
		return out, err
	}
	var versions []model.KbDocVersion
	err := s.db.Select("kb_doc_versions.metadata").
		Joins("JOIN kb_documents d ON d.id = kb_doc_versions.doc_id AND d.active_version = kb_doc_versions.version").
		Where("d.kb_id = ?", kbID).Limit(5000).Find(&versions).Error
	if err != nil {
		return out, err
	}
	sets := [4]map[string]bool{{}, {}, {}, {}}
	for _, v := range versions {
		m := v.Metadata
		sets[0][m.Category] = true
		for _, t := range m.Tags {
			sets[1][t] = true
		}
		sets[2][m.AppliesTo] = true
		for k := range m.Custom {
			sets[3][k] = true
		}
	}
	lists := [4]*[]string{&out.Categories, &out.Tags, &out.AppliesTo, &out.CustomKeys}
	for i, set := range sets {
		for k := range set {
			if k != "" {
				*lists[i] = append(*lists[i], k)
			}
		}
		sort.Strings(*lists[i])
	}
	return out, nil
}

// Tasks 返回知识库最近的后台任务，便于排查失败原因
func (s *Service) Tasks(a Actor, kbID uint) ([]model.KbTask, error) {
	if _, err := s.ManagedBase(a, kbID); err != nil {
		return nil, err
	}
	tasks := []model.KbTask{}
	err := s.db.Where("kb_id = ? AND created_at > ?", kbID, time.Now().Add(-7*24*time.Hour)).Order("id DESC").Limit(50).Find(&tasks).Error
	return tasks, err
}
