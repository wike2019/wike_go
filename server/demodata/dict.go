package demodata

import (
	"gorm.io/gorm"

	"github.com/wike2019/server/model"
)

type dictSpec struct {
	name, typ string
	sort      int
	items     [][2]string // 标签、值
}

var dictSpecs = []dictSpec{
	{"订单状态", "order_status", 1, [][2]string{{"待付款", "pending"}, {"已付款", "paid"}, {"已发货", "shipped"}, {"已完成", "done"}, {"已取消", "canceled"}}},
	{"优先级", "priority", 2, [][2]string{{"低", "low"}, {"中", "medium"}, {"高", "high"}, {"紧急", "urgent"}}},
	{"学历", "education", 3, [][2]string{{"专科", "college"}, {"本科", "bachelor"}, {"硕士", "master"}, {"博士", "doctor"}}},
	{"请假类型", "leave_type", 4, [][2]string{{"事假", "personal"}, {"病假", "sick"}, {"年假", "annual"}, {"调休", "compensatory"}}},
}

// seedDictionaries 字典类型编码已存在时整体跳过，不往现有字典里追加字典项
func seedDictionaries(tx *gorm.DB) error {
	for _, s := range dictSpecs {
		var count int64
		if err := tx.Model(&model.Dictionary{}).Where("type = ?", s.typ).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		d := model.Dictionary{Name: s.name, Type: s.typ, Enabled: true, Sort: s.sort, Remark: "演示数据"}
		if err := tx.Create(&d).Error; err != nil {
			return err
		}
		details := make([]model.DictionaryDetail, 0, len(s.items))
		for i, item := range s.items {
			details = append(details, model.DictionaryDetail{
				DictionaryID: d.ID, Label: item[0], Value: item[1], Enabled: true, Sort: i + 1,
			})
		}
		if err := tx.Create(&details).Error; err != nil {
			return err
		}
	}
	return nil
}
