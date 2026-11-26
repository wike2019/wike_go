package monitor

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/taosdata/driver-go/v3/taosWS"
)

const (
	tagLength       = 128
	pointsPerInsert = 500
)

var identPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,63}$`)

// TDStore 经 taosAdapter 的 WebSocket 接口读写 TDengine，每类指标一张超级表，每条序列一张子表
type TDStore struct {
	db       *sql.DB
	database string
	keepDays int
}

// NewTDStore 只校验参数，不建立连接；keepDays 不足 3 天时按 3 天处理，TDengine 要求 KEEP 至少为 DURATION 的 3 倍
func NewTDStore(dsn, database string, keepDays int) (*TDStore, error) {
	if !identPattern.MatchString(database) {
		return nil, fmt.Errorf("monitor.tdengine.database %q 只能包含小写字母、数字和下划线", database)
	}
	if !strings.Contains(dsn, "readTimeout=") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn += sep + "readTimeout=10s&writeTimeout=10s"
	}
	db, err := sql.Open("taosWS", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return &TDStore{db: db, database: database, keepDays: min(max(keepDays, 3), 3650)}, nil
}

func (s *TDStore) Name() string { return "tdengine" }

func (s *TDStore) Close() error { return s.db.Close() }

func (s *TDStore) Init(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("连接 TDengine 失败：%w", err)
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(
		"CREATE DATABASE IF NOT EXISTS %s KEEP %dd DURATION 1d PRECISION 'ms'", s.database, s.keepDays)); err != nil {
		return fmt.Errorf("创建数据库失败：%w", err)
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("ALTER DATABASE %s KEEP %dd", s.database, s.keepDays)); err != nil {
		return fmt.Errorf("修改数据保留时长失败：%w", err)
	}
	for _, t := range tables {
		if err := s.ensureTable(ctx, t); err != nil {
			return fmt.Errorf("创建超级表 %s 失败：%w", t.Name, err)
		}
	}
	return nil
}

// ensureTable 建表，并为已存在的旧表补上新增的字段和标签
func (s *TDStore) ensureTable(ctx context.Context, t *Table) error {
	cols := []string{"`ts` TIMESTAMP"}
	for _, f := range t.Fields {
		cols = append(cols, quoteIdent(f)+" DOUBLE")
	}
	tags := []string{"`host` VARCHAR(64)"}
	for _, tag := range t.Tags {
		tags = append(tags, fmt.Sprintf("%s VARCHAR(%d)", quoteIdent(tag), tagLength))
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("CREATE STABLE IF NOT EXISTS %s (%s) TAGS (%s)",
		s.stable(t), strings.Join(cols, ", "), strings.Join(tags, ", "))); err != nil {
		return err
	}
	existing, err := s.describe(ctx, t)
	if err != nil {
		return err
	}
	for _, f := range t.Fields {
		if !existing[f] {
			if _, err := s.db.ExecContext(ctx, fmt.Sprintf("ALTER STABLE %s ADD COLUMN %s DOUBLE", s.stable(t), quoteIdent(f))); err != nil {
				return err
			}
		}
	}
	for _, tag := range t.Tags {
		if !existing[tag] {
			if _, err := s.db.ExecContext(ctx, fmt.Sprintf("ALTER STABLE %s ADD TAG %s VARCHAR(%d)", s.stable(t), quoteIdent(tag), tagLength)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *TDStore) describe(ctx context.Context, t *Table) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "DESCRIBE "+s.stable(t))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		names[toString(values[0])] = true
	}
	return names, rows.Err()
}

func (s *TDStore) Write(ctx context.Context, host string, snaps []Snapshot) error {
	var sb strings.Builder
	n := 0
	flush := func() error {
		if n == 0 {
			return nil
		}
		_, err := s.db.ExecContext(ctx, sb.String())
		sb.Reset()
		n = 0
		return err
	}
	for _, snap := range snaps {
		ts := strconv.FormatInt(snap.Time.UnixMilli(), 10)
		for _, p := range snap.Points {
			if n == 0 {
				sb.WriteString("INSERT INTO")
			}
			s.writePoint(&sb, host, ts, p)
			if n++; n >= pointsPerInsert {
				if err := flush(); err != nil {
					return err
				}
			}
		}
	}
	return flush()
}

// writePoint 显式列出标签名和字段名，已存在的超级表即使残留了不再采集的旧字段也能正确写入
func (s *TDStore) writePoint(sb *strings.Builder, host, ts string, p *Point) {
	tagNames := make([]string, 0, len(p.Table.Tags)+1)
	tagNames = append(tagNames, "`host`")
	tags := make([]string, 0, len(p.Table.Tags)+1)
	tags = append(tags, quoteString(truncate(host, 64)))
	for i, name := range p.Table.Tags {
		v := ""
		if i < len(p.Tags) {
			v = p.Tags[i]
		}
		tagNames = append(tagNames, quoteIdent(name))
		tags = append(tags, quoteString(truncate(v, tagLength)))
	}
	cols := make([]string, 0, len(p.Values)+1)
	cols = append(cols, "`ts`")
	values := make([]string, 0, len(p.Values)+1)
	values = append(values, ts)
	for i, v := range p.Values {
		cols = append(cols, quoteIdent(p.Table.Fields[i]))
		values = append(values, formatFloat(v))
	}
	fmt.Fprintf(sb, " %s.%s USING %s (%s) TAGS (%s) (%s) VALUES (%s)",
		s.database, subTableName(p.Table, host, p.Tags), s.stable(p.Table), strings.Join(tagNames, ","),
		strings.Join(tags, ","), strings.Join(cols, ","), strings.Join(values, ","))
}

func (s *TDStore) Query(ctx context.Context, q Query) ([]Series, error) {
	m := q.Metric
	where := fmt.Sprintf("`host` = %s AND `ts` >= %d AND `ts` < %d", quoteString(q.Host), q.From.UnixMilli(), q.To.UnixMilli())
	if m.where[0] != "" {
		where += fmt.Sprintf(" AND %s = %s", quoteIdent(m.where[0]), quoteString(m.where[1]))
	}
	agg := fmt.Sprintf("%s(%s)", m.agg, quoteIdent(m.field))
	interval := fmt.Sprintf("INTERVAL(%ds) FILL(NULL)", int64(q.Step/time.Second))
	var sqlText string
	if m.SeriesTag != "" {
		tag := quoteIdent(m.SeriesTag)
		sqlText = fmt.Sprintf("SELECT _wstart, %s, %s FROM %s WHERE %s PARTITION BY %s %s SLIMIT %d",
			tag, agg, s.stable(m.table), where, tag, interval, maxSeries)
	} else {
		sqlText = fmt.Sprintf("SELECT _wstart, '', %s FROM %s WHERE %s %s", agg, s.stable(m.table), where, interval)
	}
	rows, err := s.db.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySeries := make(map[string]*Series)
	var order []string
	for rows.Next() {
		var ts, name any
		var v sql.NullFloat64
		if err := rows.Scan(&ts, &name, &v); err != nil {
			return nil, err
		}
		key := toString(name)
		series := bySeries[key]
		if series == nil {
			series = &Series{Name: key}
			bySeries[key] = series
			order = append(order, key)
		}
		sample := Sample{T: toMillis(ts)}
		if v.Valid {
			f := v.Float64
			sample.V = &f
		}
		series.Data = append(series.Data, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Series, 0, len(order))
	for _, key := range order {
		out = append(out, *bySeries[key])
	}
	sortSeries(out)
	return out, nil
}

func (s *TDStore) stable(t *Table) string {
	return s.database + "." + t.Name
}

// subTableName 由序列的全部标签哈希得到，标签值可能含有表名不允许的字符
func subTableName(t *Table, host string, tags []string) string {
	h := fnv.New64a()
	h.Write([]byte(host))
	for _, tag := range tags {
		h.Write([]byte{0})
		h.Write([]byte(tag))
	}
	return fmt.Sprintf("%s_%016x", t.Name, h.Sum64())
}

func quoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "") + "`"
}

func quoteString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// 按字节截断时避开多字节字符的中间
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

func toString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

func toMillis(v any) int64 {
	switch x := v.(type) {
	case time.Time:
		return x.UnixMilli()
	case int64:
		return x
	}
	return 0
}
