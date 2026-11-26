package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

// 流程定义的展示状态
const (
	DefDraft     = "draft"
	DefPublished = "published"
	DefDisabled  = "disabled"
)

// DefinitionInput 为新增或保存流程定义的请求；Graph、Form 为空时保留原值
type DefinitionInput struct {
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	Icon        string          `json:"icon"`
	Color       string          `json:"color"`
	Sort        int             `json:"sort"`
	Graph       json.RawMessage `json:"graph"`
	Form        json.RawMessage `json:"form"`
}

type DefinitionView struct {
	model.WfDefinition
	Status  string          `json:"status"`
	Running int64           `json:"running"`
	Total   int64           `json:"total"`
	Graph   json.RawMessage `json:"graph,omitempty"`
	Form    json.RawMessage `json:"form,omitempty"`
	Creator string          `json:"creator"`
}

func defStatus(d *model.WfDefinition) string {
	switch {
	case d.Version == 0:
		return DefDraft
	case !d.Enabled:
		return DefDisabled
	}
	return DefPublished
}

// defaultGraph 为新建流程的初始图：开始 → 审批 → 成功
const defaultGraph = `{"nodes":[{"id":"start","type":"wf-start","x":160,"y":200,"text":{"x":160,"y":236,"value":"开始"},"properties":{}},` +
	`{"id":"approve","type":"wf-approve","x":400,"y":200,"text":{"x":400,"y":242,"value":"审批"},"properties":{"approverType":"deptLeader","deptLevel":1,"mode":"any","allowReject":true,"emptyPolicy":"admin"}},` +
	`{"id":"success","type":"wf-success","x":640,"y":200,"text":{"x":640,"y":236,"value":"成功"},"properties":{}}],` +
	`"edges":[{"id":"e1","type":"wf-flow","sourceNodeId":"start","targetNodeId":"approve","properties":{}},` +
	`{"id":"e2","type":"wf-flow","sourceNodeId":"approve","targetNodeId":"success","text":{"x":520,"y":200,"value":"通过"},"properties":{}}]}`

func (s *Service) ListDefinitions(keyword, category string) ([]DefinitionView, error) {
	q := s.db.Model(&model.WfDefinition{})
	if k := strings.TrimSpace(keyword); k != "" {
		q = q.Where("name LIKE ? OR description LIKE ?", "%"+k+"%", "%"+k+"%")
	}
	if c := strings.TrimSpace(category); c != "" {
		q = q.Where("category = ?", c)
	}
	var defs []model.WfDefinition
	if err := q.Omit("graph", "form").Order("sort, id").Find(&defs).Error; err != nil {
		return nil, err
	}
	type count struct {
		DefinitionID uint
		Status       string
		N            int64
	}
	var counts []count
	if err := s.db.Model(&model.WfInstance{}).Select("definition_id, status, COUNT(*) AS n").
		Group("definition_id, status").Scan(&counts).Error; err != nil {
		return nil, err
	}
	var creators []uint
	for _, d := range defs {
		creators = append(creators, d.CreatedBy)
	}
	names := userNames(s.db, creators)
	out := make([]DefinitionView, len(defs))
	for i := range defs {
		out[i] = DefinitionView{WfDefinition: defs[i], Status: defStatus(&defs[i]), Creator: names[defs[i].CreatedBy]}
		for _, c := range counts {
			if c.DefinitionID == defs[i].ID {
				out[i].Total += c.N
				if c.Status == model.WfRunning || c.Status == model.WfReturned || c.Status == model.WfError {
					out[i].Running += c.N
				}
			}
		}
	}
	return out, nil
}

func (s *Service) findDefinition(db *gorm.DB, id uint) (*model.WfDefinition, error) {
	d := new(model.WfDefinition)
	if err := db.First(d, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return d, nil
}

func (s *Service) GetDefinition(id uint) (*DefinitionView, error) {
	d, err := s.findDefinition(s.db, id)
	if err != nil {
		return nil, err
	}
	return &DefinitionView{WfDefinition: *d, Status: defStatus(d), Graph: rawOr(d.Graph, "{}"), Form: rawOr(d.Form, `{"fields":[]}`),
		Creator: userName(s.db, d.CreatedBy)}, nil
}

func rawOr(s, def string) json.RawMessage {
	if strings.TrimSpace(s) == "" {
		return json.RawMessage(def)
	}
	return json.RawMessage(s)
}

// checkBasics 校验并规范基础信息
func checkBasics(in *DefinitionInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Category = strings.TrimSpace(in.Category)
	in.Description = strings.TrimSpace(in.Description)
	in.Icon = strings.TrimSpace(in.Icon)
	in.Color = strings.TrimSpace(in.Color)
	switch {
	case in.Name == "":
		return bizErr("流程名称不能为空")
	case utf8.RuneCountInString(in.Name) > 32:
		return bizErr("流程名称不能超过32个字符")
	case utf8.RuneCountInString(in.Category) > 16:
		return bizErr("分类不能超过16个字符")
	case utf8.RuneCountInString(in.Description) > 200:
		return bizErr("流程说明不能超过200个字符")
	case len(in.Icon) > 32 || len(in.Color) > 16:
		return bizErr("图标或颜色无效")
	}
	if in.Category == "" {
		in.Category = "通用"
	}
	return nil
}

// parseDraft 解析请求中的流程图和表单，草稿允许流程图不完整，只校验格式
func parseDraft(in *DefinitionInput) (graph, form string, err error) {
	if len(in.Graph) > 0 && string(in.Graph) != "null" {
		if len(in.Graph) > 512<<10 {
			return "", "", bizErr("流程图过大")
		}
		if _, err := ParseGraph(string(in.Graph)); err != nil {
			return "", "", err
		}
		graph = string(in.Graph)
	}
	if len(in.Form) > 0 && string(in.Form) != "null" {
		f, err := ParseForm(string(in.Form))
		if err != nil {
			return "", "", err
		}
		if err := f.Check(); err != nil {
			return "", "", err
		}
		raw, _ := json.Marshal(f)
		form = string(raw)
	}
	return graph, form, nil
}

// checkHTTPNodes HTTP 节点可以向外发请求，只允许超级管理员新增或修改。
// 按序列化结果比较属性，空数组与未填写视为相同
func checkHTTPNodes(a Actor, oldGraph, newGraph string) error {
	if a.Admin || newGraph == "" {
		return nil
	}
	collect := func(raw string) map[string]string {
		out := map[string]string{}
		g, err := ParseGraph(raw)
		if err != nil {
			return out
		}
		for _, n := range g.Nodes {
			if n.Type == NodeHTTP {
				out[n.ID] = encode(n.Properties)
			}
		}
		return out
	}
	old, cur := collect(oldGraph), collect(newGraph)
	for id, props := range cur {
		if prev, ok := old[id]; !ok || prev != props {
			return bizErr("HTTP 节点会由服务器发起网络请求，仅超级管理员可以添加或修改")
		}
	}
	return nil
}

func (s *Service) uniqueName(db *gorm.DB, name string, id uint) error {
	var count int64
	if err := db.Model(&model.WfDefinition{}).Where("name = ? AND id <> ?", name, id).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return bizErrf("流程名称「%s」已存在", name)
	}
	return nil
}

func (s *Service) CreateDefinition(a Actor, in DefinitionInput) (*model.WfDefinition, error) {
	if err := checkBasics(&in); err != nil {
		return nil, err
	}
	graph, form, err := parseDraft(&in)
	if err != nil {
		return nil, err
	}
	if err := checkHTTPNodes(a, "", graph); err != nil {
		return nil, err
	}
	if graph == "" {
		graph = defaultGraph
	}
	if form == "" {
		form = `{"fields":[]}`
	}
	d := &model.WfDefinition{Name: in.Name, Category: in.Category, Description: in.Description, Icon: in.Icon, Color: in.Color,
		Sort: in.Sort, Graph: graph, Form: form, CreatedBy: a.UserID, UpdatedBy: a.UserID}
	err = s.write(func(tx *gorm.DB) error {
		if err := s.uniqueName(tx, d.Name, 0); err != nil {
			return err
		}
		return tx.Create(d).Error
	})
	return d, err
}

func (s *Service) UpdateDefinition(a Actor, id uint, in DefinitionInput) (*model.WfDefinition, error) {
	if err := checkBasics(&in); err != nil {
		return nil, err
	}
	graph, form, err := parseDraft(&in)
	if err != nil {
		return nil, err
	}
	var d *model.WfDefinition
	err = s.write(func(tx *gorm.DB) error {
		if d, err = s.findDefinition(tx, id); err != nil {
			return err
		}
		if err := checkHTTPNodes(a, d.Graph, graph); err != nil {
			return err
		}
		if err := s.uniqueName(tx, in.Name, id); err != nil {
			return err
		}
		changed := (graph != "" && graph != d.Graph) || (form != "" && form != d.Form)
		d.Name, d.Category, d.Description, d.Icon, d.Color, d.Sort = in.Name, in.Category, in.Description, in.Icon, in.Color, in.Sort
		if graph != "" {
			d.Graph = graph
		}
		if form != "" {
			d.Form = form
		}
		if changed && d.Version > 0 {
			d.Dirty = true
		}
		d.UpdatedBy = a.UserID
		return tx.Save(d).Error
	})
	return d, err
}

func (s *Service) DeleteDefinition(id uint) error {
	return s.write(func(tx *gorm.DB) error {
		if _, err := s.findDefinition(tx, id); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.WfInstance{}).Where("definition_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return bizErrf("已有%d条申请使用该流程，不能删除，可以停用", count)
		}
		if err := tx.Where("definition_id = ?", id).Delete(&model.WfVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.WfDefinition{}, id).Error
	})
}

// Validate 校验草稿（请求中未带的部分使用已保存的草稿），返回全部问题
func (s *Service) Validate(id uint, in DefinitionInput) ([]Problem, error) {
	graph, form := string(in.Graph), string(in.Form)
	if id > 0 {
		d, err := s.findDefinition(s.db, id)
		if err != nil {
			return nil, err
		}
		if len(in.Graph) == 0 || graph == "null" {
			graph = d.Graph
		}
		if len(in.Form) == 0 || form == "null" {
			form = d.Form
		}
	}
	probs, err := s.validate(graph, form)
	if probs == nil {
		probs = []Problem{}
	}
	return probs, err
}

func (s *Service) validate(graphRaw, formRaw string) ([]Problem, error) {
	g, err := ParseGraph(graphRaw)
	if err != nil {
		return []Problem{{Message: err.Error()}}, nil
	}
	f, err := ParseForm(formRaw)
	if err != nil {
		return []Problem{{Message: err.Error()}}, nil
	}
	if err := f.Check(); err != nil {
		return []Problem{{Message: "表单：" + err.Error()}}, nil
	}
	p, probs := Analyze(g, f)
	if len(probs) > 0 {
		return probs, nil
	}
	for _, n := range p.Graph.Nodes {
		if n.Type != NodeApprove {
			continue
		}
		switch n.Properties.ApproverType {
		case ApproverUser:
			if ok, err := countIs(s.db, &model.User{}, n.Properties.UserIDs); err != nil {
				return nil, err
			} else if !ok {
				probs = append(probs, Problem{NodeID: n.ID, Message: fmt.Sprintf("审批节点「%s」的部分审批人不存在", n.Name())})
			}
		case ApproverRole:
			if ok, err := countIs(s.db, &model.Role{}, n.Properties.RoleIDs); err != nil {
				return nil, err
			} else if !ok {
				probs = append(probs, Problem{NodeID: n.ID, Message: fmt.Sprintf("审批节点「%s」的部分角色不存在", n.Name())})
			}
		}
	}
	return probs, nil
}

func countIs(db *gorm.DB, table any, ids []uint) (bool, error) {
	uniq := map[uint]bool{}
	for _, id := range ids {
		uniq[id] = true
	}
	var count int64
	if err := db.Model(table).Where("id IN ?", ids).Count(&count).Error; err != nil {
		return false, err
	}
	return int(count) == len(uniq), nil
}

// Publish 校验草稿并生成新版本，发布后自动启用
func (s *Service) Publish(a Actor, id uint, remark string) (*model.WfVersion, error) {
	d, err := s.findDefinition(s.db, id)
	if err != nil {
		return nil, err
	}
	probs, err := s.validate(d.Graph, d.Form)
	if err != nil {
		return nil, err
	}
	if len(probs) > 0 {
		return nil, &ValidationError{Problems: probs}
	}
	if utf8.RuneCountInString(remark) > 200 {
		return nil, bizErr("发布说明不能超过200个字符")
	}
	var ver *model.WfVersion
	err = s.write(func(tx *gorm.DB) error {
		cur, err := s.findDefinition(tx, id)
		if err != nil {
			return err
		}
		if cur.Graph != d.Graph || cur.Form != d.Form {
			return ErrConflict
		}
		ver = &model.WfVersion{DefinitionID: id, Version: cur.Version + 1, Name: cur.Name, Graph: cur.Graph, Form: cur.Form,
			Remark: strings.TrimSpace(remark), CreatedBy: a.UserID}
		if err := tx.Create(ver).Error; err != nil {
			return err
		}
		return tx.Model(cur).Updates(map[string]any{"version": ver.Version, "version_id": ver.ID, "dirty": false, "enabled": true,
			"updated_by": a.UserID}).Error
	})
	return ver, err
}

func (s *Service) SetEnabled(id uint, enabled bool) error {
	return s.write(func(tx *gorm.DB) error {
		d, err := s.findDefinition(tx, id)
		if err != nil {
			return err
		}
		if enabled && d.Version == 0 {
			return bizErr("流程尚未发布，请先发布")
		}
		return tx.Model(d).Update("enabled", enabled).Error
	})
}

// CopyDefinition 复制为新的草稿
func (s *Service) CopyDefinition(a Actor, id uint) (*model.WfDefinition, error) {
	var cp *model.WfDefinition
	err := s.write(func(tx *gorm.DB) error {
		d, err := s.findDefinition(tx, id)
		if err != nil {
			return err
		}
		name := d.Name + "（副本）"
		for i := 2; s.uniqueName(tx, name, 0) != nil; i++ {
			name = fmt.Sprintf("%s（副本%d）", d.Name, i)
		}
		if utf8.RuneCountInString(name) > 64 {
			return bizErr("流程名称过长，无法复制")
		}
		cp = &model.WfDefinition{Name: name, Category: d.Category, Description: d.Description, Icon: d.Icon, Color: d.Color,
			Sort: d.Sort, Graph: d.Graph, Form: d.Form, CreatedBy: a.UserID, UpdatedBy: a.UserID}
		return tx.Create(cp).Error
	})
	return cp, err
}

type VersionView struct {
	model.WfVersion
	Creator string `json:"creator"`
}

func (s *Service) Versions(id uint) ([]VersionView, error) {
	var vers []model.WfVersion
	if err := s.db.Omit("graph", "form").Where("definition_id = ?", id).Order("version DESC").Find(&vers).Error; err != nil {
		return nil, err
	}
	var ids []uint
	for _, v := range vers {
		ids = append(ids, v.CreatedBy)
	}
	names := userNames(s.db, ids)
	out := make([]VersionView, len(vers))
	for i, v := range vers {
		out[i] = VersionView{WfVersion: v, Creator: names[v.CreatedBy]}
	}
	return out, nil
}

type VersionDetail struct {
	model.WfVersion
	Graph json.RawMessage `json:"graph"`
	Form  json.RawMessage `json:"form"`
}

func (s *Service) Version(versionID uint) (*VersionDetail, error) {
	var v model.WfVersion
	if err := s.db.First(&v, versionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &VersionDetail{WfVersion: v, Graph: rawOr(v.Graph, "{}"), Form: rawOr(v.Form, `{"fields":[]}`)}, nil
}
