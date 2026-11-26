package model

type MenuMeta struct {
	Title string `json:"title"`
	Icon  string `json:"icon"`
}

type MenuButton struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
}

type Menu struct {
	ID        uint         `json:"id" gorm:"primaryKey"`
	ParentID  uint         `json:"parentId" gorm:"index"`
	Name      string       `json:"name" gorm:"uniqueIndex"`
	Path      string       `json:"path"`
	Component string       `json:"component"`
	Hidden    bool         `json:"hidden"`
	Sort      int          `json:"sort"`
	Meta      MenuMeta     `json:"meta" gorm:"embedded;embeddedPrefix:meta_"`
	Buttons   []MenuButton `json:"buttons" gorm:"serializer:json"`
	Children  []*Menu      `json:"children,omitempty" gorm:"-"`
}
