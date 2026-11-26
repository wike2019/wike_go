package model

// Api 由内核在启动时根据已注册的路由自动同步，(Path, Method) 唯一
type Api struct {
	ID          uint   `json:"id" gorm:"primaryKey"`
	Path        string `json:"path" gorm:"size:255;uniqueIndex:idx_api_path_method"`
	Method      string `json:"method" gorm:"size:16;uniqueIndex:idx_api_path_method"`
	Group       string `json:"group" gorm:"column:api_group;size:64;index"`
	Description string `json:"description"`
}

func (Api) TableName() string {
	return "sys_apis"
}
