package ctl

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type user struct {
	ID       int
	UserName string
	Age      int
}

type embedded struct {
	Ignored string `search:"true"`
}

type userQuery struct {
	embedded
	Name      string   `gorm:"column:user_name" search:"like"`
	Prefix    string   `gorm:"column:user_name" search:"rightlike"`
	Suffix    string   `gorm:"column:user_name" search:"leftlike"`
	Age       int      `search:"true" op:">"`
	Exact     int      `gorm:"type:int;column:age" search:"eq"`
	MinAge    int      `gorm:"column:age" search:"gte"`
	MaxAge    int      `gorm:"column:age" search:"lte"`
	OverAge   int      `gorm:"column:age" search:"gt"`
	UnderAge  int      `gorm:"column:age" search:"lt"`
	NotAge    int      `gorm:"column:age" search:"ne"`
	IDs       []int    `gorm:"column:id" search:"in"`
	AltName   string   `gorm:"column:user_name" search:"or"`
	Default   string   `gorm:"column:user_name" search:"true"`
	Unknown   string   `search:"unknown"`
	Empty     string   `search:"true"`
	SortField string   `gorm:"column:id" order:"desc"`
	Tags      []string `gorm:"not null"`
}

func newDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DryRun: true, Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	return db.Model(&user{})
}

func buildSQL(t *testing.T, q interface{}) (string, []interface{}) {
	t.Helper()
	db, err := GetGormColumnMap(q, newDryRunDB(t))
	if err != nil {
		t.Fatalf("GetGormColumnMap error: %v", err)
	}
	stmt := db.Find(&[]user{}).Statement
	return stmt.SQL.String(), stmt.Vars
}

func TestGetGormColumnMapAllOperators(t *testing.T) {
	q := &userQuery{
		embedded:  embedded{Ignored: "x"},
		Name:      "wi",
		Prefix:    "pre",
		Suffix:    "suf",
		Age:       18,
		Exact:     20,
		MinAge:    1,
		MaxAge:    99,
		OverAge:   2,
		UnderAge:  98,
		NotAge:    50,
		IDs:       []int{1, 2},
		AltName:   "alt",
		Default:   "def",
		Unknown:   "u",
		SortField: "any",
	}
	sql, vars := buildSQL(t, q)

	for _, want := range []string{
		"`user_name` LIKE ?",
		"`age` > ?",
		"`age` = ?",
		"`age` >= ?",
		"`age` <= ?",
		"`age` < ?",
		"`age` != ?",
		"`id` IN (?,?)",
		"OR `user_name` = ?",
		"ORDER BY",
		"`id` desc",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL missing %q:\n%s", want, sql)
		}
	}
	if strings.Contains(sql, "ignored") || strings.Contains(sql, "unknown") || strings.Contains(sql, "`empty`") {
		t.Errorf("SQL should skip anonymous, unknown and zero fields:\n%s", sql)
	}

	joined := make([]string, 0, len(vars))
	for _, v := range vars {
		if s, ok := v.(string); ok {
			joined = append(joined, s)
		}
	}
	all := strings.Join(joined, "|")
	for _, want := range []string{"%wi%", "pre%", "%suf", "alt", "def"} {
		if !strings.Contains(all, want) {
			t.Errorf("vars missing %q: %v", want, vars)
		}
	}
}

func TestGetGormColumnMapNonPointer(t *testing.T) {
	sql, _ := buildSQL(t, userQuery{Age: 10})
	if !strings.Contains(sql, "`age` > ?") {
		t.Fatalf("SQL = %s", sql)
	}
}

func TestGetGormColumnMapNotStruct(t *testing.T) {
	if _, err := GetGormColumnMap(1, newDryRunDB(t)); err == nil {
		t.Fatal("expected error for non-struct")
	}
	n := 1
	if _, err := GetGormColumnMap(&n, newDryRunDB(t)); err == nil {
		t.Fatal("expected error for pointer to non-struct")
	}
}

func TestCamelCaseToSnakeCase(t *testing.T) {
	tests := map[string]string{
		"UserName":   "user_name",
		"ID":         "id",
		"UserID":     "user_id",
		"HTTPServer": "http_server",
		"simple":     "simple",
		"Age2Value":  "age2_value",
	}
	for in, want := range tests {
		if got := CamelCaseToSnakeCase(in); got != want {
			t.Errorf("CamelCaseToSnakeCase(%q) = %q, want %q", in, got, want)
		}
	}
}
