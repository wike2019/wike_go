package model

type Dictionary struct {
	ID      uint   `json:"id" gorm:"primaryKey"`
	Name    string `json:"name"`
	Type    string `json:"type" gorm:"uniqueIndex"` // 字典类型编码，业务代码按它获取字典项
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
	Remark  string `json:"remark"`
	// CreatedBy 为创建人用户ID，数据权限据此判断字典归属；0 表示历史数据或系统创建，仅全部数据权限可见
	CreatedBy uint `json:"createdBy" gorm:"index"`
}

// DictionaryDetail 为字典项，Value 在同一字典内唯一
type DictionaryDetail struct {
	ID           uint   `json:"id" gorm:"primaryKey"`
	DictionaryID uint   `json:"dictionaryId" gorm:"index"`
	Label        string `json:"label"`
	Value        string `json:"value"`
	Extend1      string `json:"extend1"` // 冗余扩展字段，含义由使用方约定
	Extend2      string `json:"extend2"`
	Enabled      bool   `json:"enabled"`
	Sort         int    `json:"sort"`
}

// DictionaryExport 为导入导出的字典文件格式，不含ID
type DictionaryExport struct {
	Name    string                    `json:"name"`
	Type    string                    `json:"type"`
	Enabled bool                      `json:"enabled"`
	Sort    int                       `json:"sort"`
	Remark  string                    `json:"remark"`
	Details []*DictionaryDetailExport `json:"details"`
}

type DictionaryDetailExport struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Extend1 string `json:"extend1"`
	Extend2 string `json:"extend2"`
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
}
